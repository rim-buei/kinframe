package auth

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
	database "github.com/rim-buei/kinframe/internal/db"
)

// Account is a persisted SSO user row.
type Account struct {
	IsInstanceAdmin bool
	ID              string
	Provider        Provider
	ProviderSubject string
	Email           string
	DisplayName     string
	AvatarURL       string
	CreatedAt       time.Time
}

// UpsertAccount inserts or updates an account keyed by (provider, provider_subject).
func UpsertAccount(ctx context.Context, db *sql.DB, id Identity) (Account, error) {
	return RecordLogin(ctx, db, id, false)
}

// RecordLogin binds the first eligible administrator in the same SQLite
// statement that creates the account. Email changes never transfer rights.
func RecordLogin(ctx context.Context, db *sql.DB, id Identity, bootstrap bool) (Account, error) {
	if id.Provider == "" || id.ProviderSubject == "" {
		return Account{}, fmt.Errorf("identity missing provider or subject")
	}
	email := id.Email
	if email == "" {
		email = fmt.Sprintf("%s@%s.invalid", id.ProviderSubject, id.Provider)
	}
	display := id.DisplayName
	if display == "" {
		display = email
	}

	const q = `
INSERT INTO accounts (id, provider, provider_subject, email, display_name, avatar_url, last_login_at, is_instance_admin)
VALUES (?, ?, ?, ?, ?, ?,datetime('now'), ? AND NOT EXISTS(SELECT 1 FROM accounts WHERE is_instance_admin=1))
ON CONFLICT(provider, provider_subject) DO UPDATE SET
  is_instance_admin = max(accounts.is_instance_admin,excluded.is_instance_admin),
  last_login_at = excluded.last_login_at,
  email = excluded.email,
  display_name = excluded.display_name,
  avatar_url = excluded.avatar_url
RETURNING id, provider, provider_subject, email, display_name, avatar_url, created_at, is_instance_admin
`
	newID := uuid.NewString()
	var a Account
	err := db.QueryRowContext(ctx, q,
		newID, string(id.Provider), id.ProviderSubject, email, display, id.AvatarURL, bootstrap,
	).Scan(&a.ID, &a.Provider, &a.ProviderSubject, &a.Email, &a.DisplayName, &a.AvatarURL, database.Time(&a.CreatedAt), &a.IsInstanceAdmin)
	if err != nil {
		return Account{}, fmt.Errorf("upsert account: %w", err)
	}
	return a, nil
}
