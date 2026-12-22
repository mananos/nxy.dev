package transcript

import (
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/jscompat"
	"github.com/mananos/nxy.dev/v2/internal/pricing"
	"github.com/mananos/nxy.dev/v2/internal/sessionlog"
)

// Fold folds into st the bytes appended after Offset (the caller advances Offset): complete
// assistant lines go into Usage, a streamed message that grows counts once (by output delta), human
// prompts start a new turn. With since (subagent transcripts) only calls at or after it count for
// the turn.
func Fold(st *sessionlog.IncrementalState, chunk []byte, since *int64) {
	text := st.Partial + string(chunk)
	lines := strings.Split(text, "\n")
	st.Partial = lines[len(lines)-1]
	lines = lines[:len(lines)-1]
	for _, line := range lines {
		isUser := strings.Contains(line, `"type":"user"`)
		if !isUser && !strings.Contains(line, `"usage"`) {
			continue
		}
		e, ok := decodeLine([]byte(line))
		if !ok {
			continue
		}
		etype := jscompat.Get(e, "type")
		if etype == "user" {
			// a plain human prompt on the main transcript starts a new turn; tool results and
			// subagent sidechains never do
			if jscompat.Truthy(jscompat.Get(e, "isSidechain")) || jscompat.Truthy(jscompat.Get(e, "toolUseResult")) {
				continue
			}
			if _, human := humanText(e); !human {
				continue
			}
			st.Turns++
			st.TurnUsd = 0
			st.TurnUsdUnknown = 0
			if pts, valid := jscompat.ParseDate(jscompat.Get(e, "timestamp")); valid {
				st.TurnStartTs = &pts
			} else {
				st.TurnStartTs = nil
			}
			continue
		}
		if etype != "assistant" || !jscompat.Truthy(jscompat.Get(e, "message", "usage")) {
			continue
		}
		key := jscompat.String(jscompat.Or(jscompat.Get(e, "requestId"), jscompat.Get(e, "message", "id"), jscompat.Get(e, "uuid")))
		usage := pricing.ToUsage(jscompat.Get(e, "message", "usage"))
		model := jscompat.String(jscompat.Or(jscompat.Get(e, "message", "model"), "unknown"))
		synthetic := pricing.IsSyntheticModel(model)
		if synthetic && pricing.IsZeroUsage(usage) {
			continue // an internal message, not a call
		}
		ts, tsOk := jscompat.ParseDate(jscompat.Get(e, "timestamp"))
		// a call belongs to the current turn unless it predates the parent's prompt
		inTurn := since == nil || !tsOk || ts >= *since
		prevOut, seenBefore := st.Seen.Get(key)
		var usd float64
		haveUsd := false
		if !seenBefore {
			pricing.AddUsage(&st.Usage, usage)
			if c, priced := pricing.CostFor(model, usage, nil); priced {
				usd, haveUsd = c, true
			} else {
				st.UsdUnknown++
				if inTurn {
					st.TurnUsdUnknown++
				}
			}
			if haveUsd && usd > 0 {
				if _, est := pricing.EstimateBasis(model); est {
					n := 1
					if st.UsdEstimated != nil {
						n = *st.UsdEstimated + 1
					}
					st.UsdEstimated = &n
				}
			}
			st.Calls++
		} else if usage.Output > prevOut {
			delta := pricing.EmptyUsage()
			delta.Output = usage.Output - prevOut
			pricing.AddUsage(&st.Usage, delta)
			// the delta carries no input: the tier belongs to the request's whole prompt
			prompt := pricing.TotalInput(usage)
			if c, priced := pricing.CostFor(model, delta, &prompt); priced {
				usd, haveUsd = c, true
			}
		}
		if haveUsd {
			st.Usd += usd
			if inTurn {
				st.TurnUsd += usd
			}
		}
		keep := usage.Output
		if seenBefore && prevOut > keep {
			keep = prevOut
		} else if !seenBefore && keep < 0 {
			keep = 0
		}
		st.Seen.Set(key, keep)
		if !synthetic {
			m := model
			st.Model = &m
		}
		if tsOk && (st.LastTs == nil || ts > *st.LastTs) {
			v := ts
			st.LastTs = &v
		}
	}
	st.Seen.Trim()
}
