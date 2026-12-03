package repository

import (
	"context"
	"database/sql"
	"time"
)

type CompanionSettings struct {
	GreetingsEnabled bool `json:"greetings_enabled"`
	DoNotDisturb     bool `json:"do_not_disturb"`
	Resting          bool `json:"resting"`
}

type CompanionSettingsPatch struct {
	GreetingsEnabled *bool `json:"greetings_enabled"`
	DoNotDisturb     *bool `json:"do_not_disturb"`
	Resting          *bool `json:"resting"`
}

type OnlineGreeting struct {
	Message string  `json:"message"`
	GoalID  *string `json:"goal_id"`
	StepID  *string `json:"step_id"`
}

type GreetingClaim struct {
	Settings CompanionSettings `json:"settings"`
	Greeting *OnlineGreeting   `json:"greeting"`
}

type companionSettingsReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readCompanionSettings(ctx context.Context, reader companionSettingsReader, userID string) (CompanionSettings, sql.NullString, error) {
	var settings CompanionSettings
	var lastGreeted sql.NullString
	err := reader.QueryRowContext(ctx, `SELECT COALESCE(s.greetings_enabled,1),COALESCE(s.do_not_disturb,0),
		COALESCE(s.resting,0),s.last_greeted_at FROM users u
		LEFT JOIN companion_settings s ON s.user_id=u.id WHERE u.id=?`, userID).
		Scan(&settings.GreetingsEnabled, &settings.DoNotDisturb, &settings.Resting, &lastGreeted)
	return settings, lastGreeted, err
}

func GetCompanionSettings(ctx context.Context, db *sql.DB, userID string) (CompanionSettings, error) {
	settings, _, err := readCompanionSettings(ctx, db, userID)
	return settings, err
}

func UpdateCompanionSettings(ctx context.Context, db *sql.DB, userID string, patch CompanionSettingsPatch) (CompanionSettings, error) {
	var settings CompanionSettings
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return settings, err
	}
	defer tx.Rollback()
	settings, _, err = readCompanionSettings(ctx, tx, userID)
	if err != nil {
		return settings, err
	}
	if patch.GreetingsEnabled != nil {
		settings.GreetingsEnabled = *patch.GreetingsEnabled
	}
	if patch.DoNotDisturb != nil {
		settings.DoNotDisturb = *patch.DoNotDisturb
	}
	if patch.Resting != nil {
		settings.Resting = *patch.Resting
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO companion_settings(user_id,greetings_enabled,do_not_disturb,resting) VALUES(?,?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET greetings_enabled=excluded.greetings_enabled,
		do_not_disturb=excluded.do_not_disturb,resting=excluded.resting`, userID,
		settings.GreetingsEnabled, settings.DoNotDisturb, settings.Resting)
	if err != nil {
		return settings, err
	}
	return settings, tx.Commit()
}

func ClaimOnlineGreeting(ctx context.Context, db *sql.DB, userID string, now time.Time) (GreetingClaim, error) {
	var claim GreetingClaim
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return claim, err
	}
	defer tx.Rollback()
	settings, lastGreeted, err := readCompanionSettings(ctx, tx, userID)
	if err != nil {
		return claim, err
	}
	claim.Settings = settings
	if !settings.GreetingsEnabled || settings.DoNotDisturb || settings.Resting {
		return claim, tx.Commit()
	}
	now = now.UTC()
	if lastGreeted.Valid {
		last, err := time.Parse(time.RFC3339Nano, lastGreeted.String)
		if err != nil {
			return claim, err
		}
		if now.Before(last.Add(24 * time.Hour)) {
			return claim, tx.Commit()
		}
	}
	next, err := readNextLearningTask(ctx, tx, userID)
	if err != nil {
		return claim, err
	}
	greeting := OnlineGreeting{Message: "你好，今天想学点什么？"}
	if next != nil {
		greeting.Message = "欢迎回来，接着学「" + next.StepTitle + "」吧。"
		greeting.GoalID, greeting.StepID = &next.GoalID, &next.StepID
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO companion_settings(user_id,last_greeted_at) VALUES(?,?)
		ON CONFLICT(user_id) DO UPDATE SET last_greeted_at=excluded.last_greeted_at`, userID, now.Format(time.RFC3339Nano))
	if err != nil {
		return claim, err
	}
	claim.Greeting = &greeting
	return claim, tx.Commit()
}

func markCompanionResting(ctx context.Context, tx *sql.Tx, userID string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO companion_settings(user_id,resting) VALUES(?,1)
		ON CONFLICT(user_id) DO UPDATE SET resting=1`, userID)
	return err
}
