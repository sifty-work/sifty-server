package features

import (
	"context"
	"database/sql"
	"slices"
	"strconv"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/db"
)

const (
	SignUp            = "signup"
	VacancyWarnings   = "vacancy_warnings"
	DismissReasons    = "dismiss_reasons_v1"
	BrowserCollection = "browser_collection"
)

type Flag struct {
	Name        string
	Description string
	Expires     string
	Default     bool
	Public      bool
}

var Registry = []Flag{
	{Name: SignUp, Description: "Open sign-up by e-mail and providers", Expires: "2027-03-31", Default: false, Public: true},
	{Name: VacancyWarnings, Description: "Warnings about scams, fees and complaints on the vacancy page", Expires: "2027-06-30", Default: false},
	{Name: DismissReasons, Description: "Reasons, marks and signals when a vacancy is dismissed", Expires: "2027-03-01", Default: false},
	{Name: BrowserCollection, Description: "Sources that block the server are read by the extension in the user's Chrome", Expires: "2027-06-30", Default: false},
}

type FlagState struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Expires     string  `json:"expires"`
	Default     bool    `json:"default"`
	Global      bool    `json:"global"`
	Accounts    []int64 `json:"accounts"`
	Locked      bool    `json:"locked"`
}

type FlagChange struct {
	Global   *bool    `json:"global"`
	Accounts *[]int64 `json:"accounts"`
}

type Flags struct {
	db     *db.DB
	locked func() map[string]bool
}

func New(database *db.DB, locked func() map[string]bool) *Flags {
	return &Flags{db: database, locked: locked}
}

func (f *Flags) fixed() map[string]bool {
	if f.locked == nil {
		return nil
	}
	return f.locked()
}

func find(name string) (Flag, bool) {
	i := slices.IndexFunc(Registry, func(x Flag) bool { return x.Name == name })
	if i < 0 {
		return Flag{}, false
	}
	return Registry[i], true
}

func (f *Flags) globals(ctx context.Context) (map[string]bool, error) {
	rows, err := f.db.QueryContext(ctx, `SELECT name, enabled FROM feature_flag`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		var on bool
		if err := rows.Scan(&name, &on); err != nil {
			return nil, err
		}
		out[name] = on
	}
	return out, rows.Err()
}

func (f *Flags) overrides(ctx context.Context, query string, args ...any) (map[string]map[int64]bool, error) {
	rows, err := f.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[int64]bool{}
	for rows.Next() {
		var flag string
		var account int64
		var on bool
		if err := rows.Scan(&flag, &account, &on); err != nil {
			return nil, err
		}
		if out[flag] == nil {
			out[flag] = map[int64]bool{}
		}
		out[flag][account] = on
	}
	return out, rows.Err()
}

func (f *Flags) Enabled(ctx context.Context, name string, account int64) (bool, error) {
	all, err := f.For(ctx, account)
	return all[name], err
}

func (f *Flags) For(ctx context.Context, account int64) (map[string]bool, error) {
	global, err := f.globals(ctx)
	if err != nil {
		return nil, err
	}
	var own map[string]map[int64]bool
	if account != 0 {
		if own, err = f.overrides(ctx, `SELECT flag, account, enabled FROM account_feature_flag WHERE account = ?`, account); err != nil {
			return nil, err
		}
	}
	fixed := f.fixed()
	out := map[string]bool{}
	for _, flag := range Registry {
		if account == 0 && !flag.Public {
			continue
		}
		value := flag.Default
		if v, ok := global[flag.Name]; ok {
			value = v
		}
		if v, ok := own[flag.Name][account]; ok {
			value = v
		}
		if v, ok := fixed[flag.Name]; ok {
			value = v
		}
		out[flag.Name] = value
	}
	return out, nil
}

func (f *Flags) States(ctx context.Context) ([]FlagState, error) {
	global, err := f.globals(ctx)
	if err != nil {
		return nil, err
	}
	own, err := f.overrides(ctx, `SELECT flag, account, enabled FROM account_feature_flag WHERE enabled ORDER BY account`)
	if err != nil {
		return nil, err
	}
	fixed := f.fixed()
	out := []FlagState{}
	for _, flag := range Registry {
		s := FlagState{Name: flag.Name, Description: flag.Description, Expires: flag.Expires, Default: flag.Default, Global: flag.Default, Accounts: []int64{}}
		if v, ok := global[flag.Name]; ok {
			s.Global = v
		}
		if v, ok := fixed[flag.Name]; ok {
			s.Global, s.Locked = v, true
		}
		for id := range own[flag.Name] {
			s.Accounts = append(s.Accounts, id)
		}
		slices.Sort(s.Accounts)
		out = append(out, s)
	}
	return out, nil
}

func (f *Flags) Set(ctx context.Context, name string, c FlagChange) error {
	if _, ok := find(name); !ok {
		return apperr.NotFound{Message: "There is no feature called " + name + "."}
	}
	if _, ok := f.fixed()[name]; ok {
		return apperr.Conflict{Message: "The feature " + name + " is set in the settings file, so it cannot be changed here."}
	}
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if c.Global != nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO feature_flag (name, enabled) VALUES (?, ?) ON CONFLICT(name) DO UPDATE SET enabled = excluded.enabled`, name, *c.Global); err != nil {
			return err
		}
	}
	if c.Accounts != nil {
		if err := replaceAccounts(ctx, tx, name, *c.Accounts); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func replaceAccounts(ctx context.Context, tx *sql.Tx, name string, ids []int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM account_feature_flag WHERE flag = ?`, name); err != nil {
		return err
	}
	for _, id := range ids {
		exists, err := auth.AccountExists(ctx, tx, id)
		if err != nil {
			return err
		}
		if !exists {
			return apperr.NotFound{Message: "No account has id " + strconv.FormatInt(id, 10) + "."}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO account_feature_flag (account, flag, enabled) VALUES (?, ?, 1) ON CONFLICT(account, flag) DO NOTHING`, id, name); err != nil {
			return err
		}
	}
	return nil
}
