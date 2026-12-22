package transcript

import (
	"sort"

	"github.com/mananos/nxy.dev/v2/internal/jscompat"
	"github.com/mananos/nxy.dev/v2/internal/metrics"
	"github.com/mananos/nxy.dev/v2/internal/pricing"
	"github.com/mananos/nxy.dev/v2/internal/sessionlog"
)

const defaultCacheBreakThreshold = 100000

// addCount increases the counter at k by n (a new key goes last, as `obj[k] = (obj[k] || 0) + n`).
func addCount(o *sessionlog.OrderedMap[int], k string, n int) {
	o.Set(k, o.Values[k]+n)
}

// ProjectSlug is the per-project folder name Claude Code derives from the working directory:
// every non-alphanumeric UTF-16 unit becomes "-" (an emoji gives two).
func ProjectSlug(cwd string) string {
	return jscompat.ReplaceUnits(cwd, func(u rune) bool {
		return (u >= 'A' && u <= 'Z') || (u >= 'a' && u <= 'z') || (u >= '0' && u <= '9')
	}, "-")
}

type bucketSet struct {
	keys    []string
	buckets map[string]*metrics.Bucket
}

func (s *bucketSet) get(k string) *metrics.Bucket {
	if s.buckets == nil {
		s.buckets = map[string]*metrics.Bucket{}
	}
	b, ok := s.buckets[k]
	if !ok {
		b = metrics.NewBucket()
		s.buckets[k] = b
		s.keys = append(s.keys, k)
	}
	return b
}

func finishAll(s *bucketSet) sessionlog.OrderedMap[metrics.Finished] {
	var out sessionlog.OrderedMap[metrics.Finished]
	for _, k := range s.keys {
		out.Set(k, s.buckets[k].Finish())
	}
	return out
}

// ParseSession aggregates one session. read returns the bytes of a transcript file (an error
// means unreadable: the file counts as empty). The files of the session share one uuid set, so a
// line copied between them is counted once.
func ParseSession(ref sessionlog.SessionRef, subs []sessionlog.Subagent, read func(path string) ([]byte, error), opts sessionlog.SessionOpts) sessionlog.Session {
	includeSubagents := opts.IncludeSubagents == nil || *opts.IncludeSubagents
	threshold := float64(defaultCacheBreakThreshold)
	if opts.CacheBreakThreshold != nil {
		threshold = *opts.CacheBreakThreshold
	}
	readFile := func(p string) ([]byte, bool) {
		data, err := read(p)
		return data, err == nil
	}
	seen := NewUUIDSet()
	mainData, mainOk := readFile(ref.Path)
	main := ParseFile(ref.Path, mainData, mainOk, FileOpts{Since: opts.Since, Seen: seen})

	total := metrics.NewBucket()
	mainBucket := metrics.NewBucket()
	subBucket := metrics.NewBucket()
	var byModel, bySkill bucketSet
	type typeEntry struct {
		b      *metrics.Bucket
		agents int
	}
	var typeKeys []string
	byType := map[string]*typeEntry{}
	cacheBreaks := []metrics.Break{}
	agents := []sessionlog.Agent{}
	var timingRuns []metrics.Run

	var filesRead, filesEdited orderedSet
	for _, p := range main.Tools.FilesRead {
		filesRead.add(p)
	}
	for _, p := range main.Tools.FilesEdited {
		filesEdited.add(p)
	}
	var toolCalls sessionlog.OrderedMap[int]
	for _, k := range main.Tools.Calls.Keys {
		toolCalls.Set(k, main.Tools.Calls.Values[k])
	}
	bash := main.Tools.Bash

	ingest := func(call metrics.Call, agentType *string) {
		total.Add(call)
		if agentType != nil {
			subBucket.Add(call)
		} else {
			mainBucket.Add(call)
		}
		byModel.get(call.Model).Add(call)
		if call.Skill != nil && *call.Skill != "" {
			bySkill.get(*call.Skill).Add(call)
		}
		u := call.Usage
		uncached := u.Input + u.CacheWrite5m + u.CacheWrite1h
		if uncached > threshold {
			written := pricing.EmptyUsage()
			written.CacheWrite5m, written.CacheWrite1h, written.Input = u.CacheWrite5m, u.CacheWrite1h, u.Input
			pt := pricing.TotalInput(u)
			ttl := "5m"
			if u.CacheWrite1h > 0 {
				ttl = "1h"
			}
			var usd *float64
			if v, ok := pricing.CostFor(call.Model, written, &pt); ok {
				usd = &v
			}
			cacheBreaks = append(cacheBreaks, metrics.Break{
				Ts:        call.Ts,
				Uncached:  uncached,
				Total:     pt,
				AgentType: copyPtr(agentType),
				Cause:     metrics.BreakCause(call),
				TTL:       ttl,
				USD:       usd,
			})
		}
	}

	for _, c := range main.Calls {
		ingest(c, nil)
	}

	firstTs, lastTs := main.FirstTs, main.LastTs
	if includeSubagents {
		for _, f := range subs {
			link, hasLink := main.AgentLinks.Links[f.AgentID]
			var linkType, linkDesc, linkModel any = jscompat.Undefined, jscompat.Undefined, jscompat.Undefined
			if hasLink {
				linkType, linkDesc, linkModel = link.AgentType, link.Description, link.Model
			}
			agentType := jscompat.String(jscompat.Or(jscompat.Get(f.Meta, "agentType"), linkType, "unknown"))
			data, ok := readFile(f.Path)
			id := f.AgentID
			parsed := ParseFile(f.Path, data, ok, FileOpts{AgentID: &id, Since: opts.Since, Seen: seen})
			if len(parsed.Calls) == 0 && parsed.FirstTs == nil {
				continue
			}
			b := metrics.NewBucket()
			for _, c := range parsed.Calls {
				ingest(c, &agentType)
				b.Add(c)
			}
			at := byType[agentType]
			if at == nil {
				at = &typeEntry{b: metrics.NewBucket()}
				byType[agentType] = at
				typeKeys = append(typeKeys, agentType)
			}
			at.agents++
			for _, c := range parsed.Calls {
				at.b.Add(c)
			}
			var timing *metrics.Timing
			if opts.Timing {
				t := metrics.AgentTiming(Events(data))
				timing = &t
				timingRuns = append(timingRuns, metrics.Run{AgentType: agentType, Timing: timing})
			}
			var duration *int64
			if parsed.FirstTs != nil && parsed.LastTs != nil {
				d := *parsed.LastTs - *parsed.FirstTs
				duration = &d
			}
			agents = append(agents, sessionlog.Agent{
				AgentID:     f.AgentID,
				AgentType:   agentType,
				Description: jscompat.Or(jscompat.Get(f.Meta, "description"), linkDesc, ""),
				Model:       jscompat.Or(parsed.Meta.Model, linkModel, nil),
				Finished:    b.Finish(),
				DurationMs:  duration,
				Timing:      timing,
			})
			for _, k := range parsed.Tools.Calls.Keys {
				addCount(&toolCalls, k, parsed.Tools.Calls.Values[k])
			}
			for _, p := range parsed.Tools.FilesRead {
				filesRead.add(p)
			}
			for _, p := range parsed.Tools.FilesEdited {
				filesEdited.add(p)
			}
			bash.Calls += parsed.Tools.Bash.Calls
			bash.ResultLines += parsed.Tools.Bash.ResultLines
			bash.ResultChars += parsed.Tools.Bash.ResultChars
			bash.Interrupted += parsed.Tools.Bash.Interrupted
			if parsed.FirstTs != nil && (firstTs == nil || *parsed.FirstTs < *firstTs) {
				v := *parsed.FirstTs
				firstTs = &v
			}
			if parsed.LastTs != nil && (lastTs == nil || *parsed.LastTs > *lastTs) {
				v := *parsed.LastTs
				lastTs = &v
			}
		}
	}

	var byAgentType sessionlog.OrderedMap[sessionlog.AgentTypeBucket]
	for _, k := range typeKeys {
		e := byType[k]
		byAgentType.Set(k, sessionlog.AgentTypeBucket{Finished: e.b.Finish(), Agents: e.agents})
	}
	usage := total.Finish()
	var wall int64
	if firstTs != nil && lastTs != nil {
		wall = *lastTs - *firstTs
	}
	sort.SliceStable(agents, func(i, j int) bool {
		return agents[i].TotalInput+agents[i].Usage.Output > agents[j].TotalInput+agents[j].Usage.Output
	})
	s := sessionlog.Session{
		SessionID:   ref.SessionID,
		Project:     ref.Project,
		Cwd:         main.Meta.Cwd,
		Version:     main.Meta.Version,
		GitBranch:   main.Meta.GitBranch,
		FirstTs:     firstTs,
		LastTs:      lastTs,
		WallMs:      wall,
		ActiveMs:    main.ActiveMs,
		Turns:       main.Turns,
		Prompts:     main.Prompts,
		Usage:       usage,
		Main:        mainBucket.Finish(),
		Subagents:   subBucket.Finish(),
		ByModel:     finishAll(&byModel),
		ByAgentType: byAgentType,
		BySkill:     finishAll(&bySkill),
		Agents:      agents,
		Tools: sessionlog.SessionTools{
			Calls:           toolCalls,
			FilesRead:       nonNil(filesRead.list),
			FilesEdited:     nonNil(filesEdited.list),
			FilesEditedMain: append([]string{}, main.Tools.FilesEdited...),
			Bash:            bash,
		},
		CacheBreaks:   cacheBreaks,
		TTLWhatIf:     metrics.HourTTLWhatIf(main.Calls), // Claude Code picks the TTL per bucket; this is the main conversation's
		UnknownModels: usage.UnknownModels,
	}
	if opts.Timing {
		t := metrics.SummarizeTiming(timingRuns)
		s.AgentTiming = &t
	}
	return s
}
