package metrics

// web creates and registers the web mode's request metrics
// (webtiming.Timer's).
func (m *Metrics) web() {
	m.WebRequests = histogram("web_request_duration_seconds",
		"Duration of the web mode's requests, event streams excluded, by route, method and status class.",
		callBuckets, "route", "method", "status")
	m.WebStreams = counter("web_streams_total", "Web mode event streams that ended, by route and status class.",
		"route", "status")
	m.WebStreamsOpen = gauge("web_streams_open", "Web mode event streams open, by route.", "route")
	m.WebStreamsRefused = counter("web_streams_refused_total",
		"Web mode event streams refused because every stream slot was taken, by route.", "route")
	m.Registry.MustRegister(m.WebRequests, m.WebStreams, m.WebStreamsOpen, m.WebStreamsRefused)
}
