package keyboard

type testOutput struct {
	events   []Event
	err      error
	failAt   int
	failures map[int]error
}

func (o *testOutput) Send(ev Event) error {
	o.events = append(o.events, ev)
	if o.failures != nil {
		return o.failures[len(o.events)]
	}
	if o.failAt != 0 && len(o.events) != o.failAt {
		return nil
	}
	return o.err
}
