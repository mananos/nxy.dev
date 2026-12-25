package chat

import "slices"

// OpenQuestions keeps which questions of a conversation that goes on are open,
// without going through all of it each time it is asked: items are only added at
// the end, and a question that was closed is not opened again. The zero value
// is ready; another conversation takes another one.
type OpenQuestions struct {
	read int // the items before it were looked at
	at   []int
}

// Of are the items of c that are open questions, in order. What it gives holds
// until the next call.
func (o *OpenQuestions) Of(c Chat) []int {
	if len(c.Items) < o.read {
		o.read, o.at = 0, o.at[:0]
	}
	o.at = slices.DeleteFunc(o.at, func(i int) bool { return !c.Items[i].asks() })
	for ; o.read < len(c.Items); o.read++ {
		if c.Items[o.read].asks() {
			o.at = append(o.at, o.read)
		}
	}
	return o.at
}

func (it *Item) asks() bool { return it.Kind == KindQuestion && it.Open }
