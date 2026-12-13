package space

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rim-buei/kinframe/internal/db"
)

func setupStore(t *testing.T) (*Store, string, string) {
	t.Helper()
	ctx := context.Background()
	database, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := db.Migrate(ctx, database); err != nil {
		t.Fatal(err)
	}
	_, err = database.Exec(`
INSERT INTO accounts (id, provider, provider_subject, email, display_name) VALUES
 ('a1', 'google', 's1', 'a1@example.com', 'A One'),
 ('a2', 'google', 's2', 'a2@example.com', 'A Two')
`)
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(database), "a1", "a2"
}

func TestCreateListInviteAccept(t *testing.T) {
	ctx := context.Background()
	st, owner, guest := setupStore(t)

	sw, err := st.CreateSpace(ctx, "Family", owner)
	if err != nil {
		t.Fatal(err)
	}
	if sw.Role != RoleOwner || sw.Space.Slug != "family" {
		t.Fatalf("unexpected: %+v", sw)
	}

	list, err := st.ListSpacesForAccount(ctx, owner)
	if err != nil || len(list) != 1 {
		t.Fatalf("list owner: %v %d", err, len(list))
	}
	if _, err := st.ListSpacesForAccount(ctx, guest); err != nil {
		t.Fatal(err)
	}

	created, err := st.CreateInvite(ctx, sw.Space.ID, owner, RoleEditor, nil, nil)
	if err != nil || created.Token == "" {
		t.Fatalf("invite: %+v %v", created, err)
	}

	sp, mem, err := st.AcceptInvite(ctx, created.Token, guest)
	if err != nil {
		t.Fatal(err)
	}
	if sp.ID != sw.Space.ID || mem.Role != RoleEditor {
		t.Fatalf("accept: %+v %+v", sp, mem)
	}

	// Upgrade-only: viewer invite should not demote editor.
	inv2, err := st.CreateInvite(ctx, sw.Space.ID, owner, RoleViewer, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, mem2, err := st.AcceptInvite(ctx, inv2.Token, guest)
	if err != nil {
		t.Fatal(err)
	}
	if mem2.Role != RoleEditor {
		t.Fatalf("demoted to %s", mem2.Role)
	}

	if _, _, err := st.RequireMembership(ctx, sw.Space.Slug, guest, RoleEditor); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.RequireMembership(ctx, sw.Space.Slug, guest, RoleAdmin); err != ErrForbidden {
		t.Fatalf("want forbidden, got %v", err)
	}
}

func TestRevokeAndAuthz(t *testing.T) {
	ctx := context.Background()
	st, owner, guest := setupStore(t)
	sw, err := st.CreateSpace(ctx, "S", owner)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := st.CreateInvite(ctx, sw.Space.ID, owner, RoleViewer, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RevokeInvite(ctx, sw.Space.ID, inv.Invite.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.AcceptInvite(ctx, inv.Token, guest); err != ErrInviteGone {
		t.Fatalf("want gone, got %v", err)
	}

	if err := st.SoftDeleteSpace(ctx, sw.Space.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.RequireMembership(ctx, sw.Space.ID, owner, RoleOwner); err != ErrNotFound {
		t.Fatalf("deleted space: %v", err)
	}
}

func TestMemberManagement(t *testing.T) {
	ctx := t.Context()
	st, owner, guest := setupStore(t)
	sw, err := st.CreateSpace(ctx, "Family", owner)
	if err != nil {
		t.Fatal(err)
	}
	id := sw.Space.ID
	invite, err := st.CreateInvite(ctx, id, owner, RoleViewer, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = st.AcceptInvite(ctx, invite.Token, guest); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []Role{RoleViewer, RoleEditor, RoleAdmin, RoleOwner} {
		if err := st.RemoveMember(ctx, id, owner, actor); err != ErrForbidden {
			t.Errorf("%s removed owner: %v", actor, err)
		}
		if err := st.UpdateMemberRole(ctx, id, owner, RoleViewer, actor); err != ErrForbidden {
			t.Errorf("%s changed owner: %v", actor, err)
		}
	}
	for _, actor := range []Role{RoleViewer, RoleEditor} {
		if err := st.RemoveMember(ctx, id, guest, actor); err != ErrForbidden {
			t.Fatal(actor, err)
		}
		if err := st.UpdateMemberRole(ctx, id, guest, RoleEditor, actor); err != ErrForbidden {
			t.Fatal(actor, err)
		}
	}
	if err = st.UpdateMemberRole(ctx, id, guest, RoleEditor, RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err = st.UpdateMemberRole(ctx, id, guest, RoleAdmin, RoleAdmin); err != ErrForbidden {
		t.Fatal(err)
	}
	if err = st.UpdateMemberRole(ctx, id, guest, RoleAdmin, RoleOwner); err != nil {
		t.Fatal(err)
	}
	if err = st.UpdateMemberRole(ctx, id, guest, RoleViewer, RoleAdmin); err != ErrForbidden {
		t.Fatal(err)
	}
	if err = st.RemoveMember(ctx, id, guest, RoleAdmin); err != ErrForbidden {
		t.Fatal(err)
	}
	if err = st.RemoveMember(ctx, id, guest, RoleOwner); err != nil {
		t.Fatal(err)
	}
}

func TestInviteUseRollsBackWithMembership(t *testing.T) {
	st, owner, guest := setupStore(t)
	ctx := t.Context()
	sw, err := st.CreateSpace(ctx, "Family", owner)
	if err != nil {
		t.Fatal(err)
	}
	one := 1
	inv, err := st.CreateInvite(ctx, sw.Space.ID, owner, RoleViewer, nil, &one)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = st.AcceptInvite(ctx, inv.Token, "missing-account"); err == nil {
		t.Fatal("membership should fail")
	}
	if _, _, err = st.AcceptInvite(ctx, inv.Token, guest); err != nil {
		t.Fatal(err)
	}
	if _, _, err = st.AcceptInvite(ctx, inv.Token, guest); err != ErrInviteGone {
		t.Fatal(err)
	}
}
