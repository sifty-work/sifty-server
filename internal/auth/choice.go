package auth

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/sifty-works/sifty-server/internal/db"
)

type Choice struct {
	Provider      string `json:"provider"`
	ModelCheck    string `json:"modelCheck"`
	ModelAnswers  string `json:"modelAnswers"`
	AllowPaidBulk bool   `json:"allowPaidBulk"`
	DailyLimit    int    `json:"dailyLimit"`
}

func GetChoice(ctx context.Context, database *db.DB, accountID int64) (Choice, error) {
	rows, err := database.QueryContext(ctx,
		`SELECT key, value FROM account_setting WHERE account = ? AND key IN ('model_provider','model_check','model_answers','model_paid_bulk','model_daily_limit')`,
		accountID)
	if err != nil {
		return Choice{}, err
	}
	defer rows.Close()
	var c Choice
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return Choice{}, err
		}
		switch key {
		case "model_provider":
			c.Provider = value
		case "model_check":
			c.ModelCheck = value
		case "model_answers":
			c.ModelAnswers = value
		case "model_paid_bulk":
			c.AllowPaidBulk = value == "1"
		case "model_daily_limit":
			c.DailyLimit, _ = strconv.Atoi(value)
		}
	}
	return c, rows.Err()
}

func SetChoice(ctx context.Context, database *db.DB, accountID int64, c Choice) error {
	paidBulk := "0"
	if c.AllowPaidBulk {
		paidBulk = "1"
	}
	pairs := [][2]string{
		{"model_provider", c.Provider},
		{"model_check", c.ModelCheck},
		{"model_answers", c.ModelAnswers},
		{"model_paid_bulk", paidBulk},
		{"model_daily_limit", strconv.Itoa(c.DailyLimit)},
	}
	for _, kv := range pairs {
		if _, err := database.ExecContext(ctx,
			`INSERT OR REPLACE INTO account_setting (account, key, value) VALUES (?, ?, ?)`,
			accountID, kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

func HasChoice(ctx context.Context, database *db.DB, accountID int64) (bool, error) {
	var v sql.NullString
	err := database.QueryRowContext(ctx,
		`SELECT value FROM account_setting WHERE account = ? AND key = 'model_provider'`,
		accountID).Scan(&v)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil && v.Valid && v.String != "", err
}
