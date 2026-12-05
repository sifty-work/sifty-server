package answer

import (
	"context"

	"github.com/sifty-works/sifty-server/internal/formread"
)

type Vacancy struct {
	ID      int64
	Title   string
	Company string
	Text    string
}

type Source string

const (
	SourceMyData Source = "my_data"
	SourceQA     Source = "qa"
)

type Answer struct {
	Values           []string `json:"values,omitempty"`
	Source           Source   `json:"source,omitempty"`
	Note             string   `json:"note,omitempty"`
	ExtensionKey     string   `json:"extensionKey,omitempty"`
	ExtensionOptions []string `json:"extensionOptions,omitempty"`
	formread.Basis
}

type Answers map[string]Answer

type Value struct {
	Text  string
	Match []string
}

type QA struct {
	Question string
	Answer   string
	Company  string
}

type Said struct {
	Text    string
	Company string
}

type Stance int

const (
	StanceNone Stance = iota
	StanceYes
	StanceNo
	StanceOutside
)

type Holder struct {
	Relocation Stance
	Remote     Stance
	Hybrid     Stance
}

type VacancyFacts struct {
	Countries     []string
	Holders       []Holder
	AppliedBefore bool
}

type Known struct {
	Values          map[string][]Value
	QA              []QA
	Said            []Said
	Evidence        string
	Contacts        []string
	Names           []string
	Authorized      func(label string) (eligible bool, note string, ok bool)
	Countries       func(text string) []string
	Covered         func(codes []string) (all, any, stated bool)
	Employers       []string
	ExtensionValues map[string][]Value
}

type Data interface {
	Known(ctx context.Context) (Known, error)
	Vacancy(ctx context.Context, id int64) (VacancyFacts, error)
}

type Rest interface {
	Complete(ctx context.Context, v Vacancy, k Known, f formread.Form, have Answers) (Answers, error)
}

type Answerer interface {
	Answer(ctx context.Context, v Vacancy, f formread.Form, have Answers) (Answers, error)
}
