package v1

// Redact keeps messages, tool inputs and metadata out of Kratos request logs.
func (*ChatRequest) Redact() string {
	return "<redacted>"
}
