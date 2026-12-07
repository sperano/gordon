package claude

// maxOpenCalls bounds the tool calls remembered while waiting for their
// result. A call evicted, or one from before the log read began, still
// gets its result; only its tool name is unknown when the result comes.
const maxOpenCalls = 4096

// orderCompactFactor bounds the order queue, closed calls included, to this
// many times maxOpenCalls.
const orderCompactFactor = 2

// openCalls maps the ID of each tool call waiting for its result to the
// tool's name, oldest first.
type openCalls struct {
	names map[string]openCall
	order []openedAt
	seq   uint64
}

// openCall is an open call's tool name and when it was opened.
type openCall struct {
	name string
	seq  uint64
}

// openedAt is an entry of order: a call ID and when it was opened. An
// entry whose seq is not the call's current one is stale: the call was
// closed, and maybe opened again later.
type openedAt struct {
	id  string
	seq uint64
}

func newOpenCalls() *openCalls { return &openCalls{names: make(map[string]openCall)} }

// open records a call; the oldest open call goes when maxOpenCalls are.
func (c *openCalls) open(id, name string) {
	if call, ok := c.names[id]; ok {
		c.names[id] = openCall{name: name, seq: call.seq}
		return
	}
	for len(c.names) >= maxOpenCalls {
		c.evictOldest()
	}
	if len(c.order) >= orderCompactFactor*maxOpenCalls {
		c.compact()
	}
	c.seq++
	c.order = append(c.order, openedAt{id: id, seq: c.seq})
	c.names[id] = openCall{name: name, seq: c.seq}
}

// current reports whether e is the entry of a call still open.
func (c *openCalls) current(e openedAt) bool {
	call, ok := c.names[e.id]
	return ok && call.seq == e.seq
}

// compact drops the stale entries from order.
func (c *openCalls) compact() {
	open := c.order[:0]
	for _, e := range c.order {
		if c.current(e) {
			open = append(open, e)
		}
	}
	c.order = open
}

// lookup returns an open call's tool name and whether the call is open.
func (c *openCalls) lookup(id string) (string, bool) {
	call, ok := c.names[id]
	return call.name, ok
}

// close forgets a call and returns its tool's name, empty when it is not
// open.
func (c *openCalls) close(id string) string {
	name := c.names[id].name
	delete(c.names, id)
	if len(c.names) == 0 {
		c.order = c.order[:0]
	}
	return name
}

// evictOldest forgets the oldest call still open; order also holds stale
// entries of calls closed since, which it skips.
func (c *openCalls) evictOldest() {
	for len(c.order) > 0 {
		e := c.order[0]
		c.order = c.order[1:]
		if c.current(e) {
			delete(c.names, e.id)
			return
		}
	}
}
