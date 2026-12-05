package plugins

import "fmt"

// Codes for a source the catalog could not read. The apps translate them; the detail only goes to the logs.
const (
	IndexUnreachable = "index_unreachable"
	IndexNotFound    = "index_not_found"
	IndexHTTPError   = "index_http_error"
	IndexInvalid     = "index_invalid"
)

// SourceProblem is a source the catalog could not read.
type SourceProblem struct {
	Tier   string `json:"tier"`
	URL    string `json:"url"`
	Code   string `json:"code"`
	Status int    `json:"status,omitempty"`
	Detail string `json:"-"`
}

func (p *SourceProblem) Error() string {
	return fmt.Sprintf("index %s: %s %s", p.URL, p.Code, p.Detail)
}

func indexProblem(src Source, code string, status int, detail string) *SourceProblem {
	return &SourceProblem{Tier: src.Tier, URL: src.URL, Code: code, Status: status, Detail: detail}
}
