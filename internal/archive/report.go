package archive

// Reporter is told how a run is going.
type Reporter interface {
	// Progress announces a step. brief is a shorter form of message, for a
	// line that is rewritten.
	Progress(message, brief string)
	// Warn tells that something unexpected happened and the run goes on.
	Warn(message string)
	// Fail tells what could not be done.
	Fail(message string)
}

// silent is used when no Reporter is given.
type silent struct{}

func (silent) Progress(string, string) {}
func (silent) Warn(string)             {}
func (silent) Fail(string)             {}

func (a *Archiver) report() Reporter {
	if a.Reporter == nil {
		return silent{}
	}
	return a.Reporter
}
