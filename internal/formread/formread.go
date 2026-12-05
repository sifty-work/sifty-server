package formread

import "context"

const (
	KindShortText      = "short_text"
	KindLongText       = "long_text"
	KindChoice         = "choice"
	KindMultipleChoice = "multiple_choice"
	KindYesNo          = "yes_no"
	KindFile           = "file"
	KindCustom         = "custom"
)

type Basis struct {
	Asks    []string `json:"asks"`
	Sources []string `json:"sources"`
}

type Field struct {
	ID               string   `json:"key"`
	Label            string   `json:"label"`
	Kind             string   `json:"kind"`
	Required         bool     `json:"required"`
	Options          []string `json:"options"`
	Values           []string `json:"values"`
	Source           string   `json:"source"`
	Note             string   `json:"note"`
	ExtensionKey     string   `json:"extensionKey,omitempty"`
	ExtensionOptions []string `json:"extensionOptions,omitempty"`
	Basis
	Ready    bool      `json:"ready"`
	Revision int64     `json:"revision"`
	Removed  bool      `json:"removed,omitempty"`
	Changed  bool      `json:"changed,omitempty"`
	Versions []Version `json:"versions"`
	Version  int       `json:"version"`
	Limit    int       `json:"limit,omitempty"`
	Generic  []string  `json:"generic"`
	Long     bool      `json:"long"`
	Confirm  bool      `json:"confirm"`
}

type Form struct {
	URL    string
	System string
	Fields []Field
	Text   string
}

type FormReader interface {
	Read(ctx context.Context, url string) (Form, error)
}
