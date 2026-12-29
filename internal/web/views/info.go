// Package views holds the templ components of the web UI.
package views

// Info describes the running release. The UI shows it in the footer, so that a
// deploy test can see which version, commit and schema an environment runs.
type Info struct {
	Version string
	Commit  string
	Env     string
	BaseURL string
	Schema  int
}

// ShortCommit returns the first 7 characters of the commit SHA.
func (i Info) ShortCommit() string {
	if len(i.Commit) > 7 {
		return i.Commit[:7]
	}
	return i.Commit
}

// IsProduction reports whether the app runs in production.
func (i Info) IsProduction() bool {
	return i.Env == "production"
}
