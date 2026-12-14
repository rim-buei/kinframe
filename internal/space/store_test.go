package space

import (
	"context"
	"testing"

	"github.com/rim-buei/kinframe/internal/testutil"
)

func setupStore(t *testing.T) (*Store, string, string) {
	t.Helper()

	database := testutil.Database(t, t.TempDir())
	_, err := database.Exec(`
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

	if err := st.SoftDeleteSpace(ctx, sw.Space.ID, owner); err != nil {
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
	for _, role := range []string{"admin", "editor"} {
		if _, err := st.db.Exec("INSERT INTO accounts(id,provider,provider_subject,email) VALUES (?,'google',?,?)", role, role, role+"@example.org"); err != nil {
			t.Fatal(err)
		}
		if _, err := st.db.Exec("INSERT INTO memberships(id,space_id,account_id,role) VALUES(?,?,?,?)", role, id, role, role); err != nil {
			t.Fatal(err)
		}
	}
	for _, actor := range []string{guest, "editor", "admin", owner} {
		if err := st.RemoveMember(ctx, id, owner, actor); err != ErrForbidden {
			t.Errorf("%s removed owner: %v", actor, err)
		}
		if err := st.UpdateMemberRole(ctx, id, owner, RoleViewer, actor); err != ErrForbidden {
			t.Errorf("%s changed owner: %v", actor, err)
		}
	}
	for _, actor := range []string{guest, "editor"} {
		if err := st.RemoveMember(ctx, id, guest, actor); err != ErrForbidden {
			t.Fatal(actor, err)
		}
		if err := st.UpdateMemberRole(ctx, id, guest, RoleEditor, actor); err != ErrForbidden {
			t.Fatal(actor, err)
		}
	}
	if err = st.UpdateMemberRole(ctx, id, guest, RoleEditor, "admin"); err != nil {
		t.Fatal(err)
	}
	if err = st.UpdateMemberRole(ctx, id, guest, RoleAdmin, "admin"); err != ErrForbidden {
		t.Fatal(err)
	}
	if err = st.UpdateMemberRole(ctx, id, guest, RoleAdmin, owner); err != nil {
		t.Fatal(err)
	}
	if err = st.UpdateMemberRole(ctx, id, guest, RoleViewer, "admin"); err != ErrForbidden {
		t.Fatal(err)
	}
	if err = st.RemoveMember(ctx, id, guest, "admin"); err != ErrForbidden {
		t.Fatal(err)
	}
	if err = st.RemoveMember(ctx, id, guest, owner); err != nil {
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

func TestMembershipWritesRequireCurrentAccess(t *testing.T) {
	ctx := t.Context()
	st, owner, guest := setupStore(t)
	sw, err := st.CreateSpace(ctx, "Trip", owner)
	if err != nil {
		t.Fatal(err)
	}
	id := sw.Space.ID
	inv, err := st.CreateInvite(ctx, id, owner, RoleAdmin, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.AcceptInvite(ctx, inv.Token, guest); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateMemberRole(ctx, id, guest, RoleViewer, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateInvite(ctx, id, guest, RoleViewer, nil, nil); err != ErrForbidden {
		t.Fatal(err)
	}
	if err := st.SoftDeleteSpace(ctx, id, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateInvite(ctx, id, owner, RoleViewer, nil, nil); err != ErrForbidden {
		t.Fatal(err)
	}
	if err := st.RemoveMember(ctx, id, guest, owner); err != ErrNotFound {
		t.Fatal(err)
	}
	if err := st.UpdateMemberRole(ctx, id, guest, RoleEditor, owner); err != ErrNotFound {
		t.Fatal(err)
	}
	if err := st.RestoreSpace(ctx, id, owner); err != nil {
		t.Fatal(err)
	}
	if m, err := st.GetMembership(ctx, id, guest); err != nil || m.Role != RoleViewer {
		t.Fatal(m, err)
	}
}
