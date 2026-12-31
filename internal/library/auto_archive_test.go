package library

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rim-buei/kinframe/internal/storage"
)

func TestArchiveDue(t *testing.T) {
	p := archivePolicy{Mode: "custom", Class: storage.ClassInstant, Days: 180, Since: 1000}
	al := album{task: task{State: stateHot}}
	if al.archiveDue(archivePolicy{}) != 0 || al.archiveDue(p) != 1000+180*daySeconds {
		t.Fatal("existing album should start at activation")
	}
	al.LastMediaChangeAt = 2000
	al.touch()
	if al.archiveDue(p) != 2000+180*daySeconds {
		t.Fatal("metadata must not postpone archiving")
	}
	al.Auto = archivePolicy{Mode: "off"}
	if al.archiveDue(p) != 0 {
		t.Fatal("opt-out ignored")
	}
	al.Auto = archivePolicy{Mode: "custom", Days: 30, Class: storage.ClassDeepArchive, Since: 3000}
	if al.archiveDue(archivePolicy{}) != 3000+30*daySeconds || al.effectivePolicy(p).Class != storage.ClassDeepArchive {
		t.Fatal("custom policy ignored")
	}
	al.Auto = archivePolicy{Since: 4000}
	if al.archiveDue(p) != 4000+180*daySeconds {
		t.Fatal("returning to inheritance should restart countdown")
	}
	for _, state := range []string{stateGlacier, stateArchiving, stateRestoring, stateFailed, stateAlbumTrash, stateDeleting, stateDeleted} {
		al.State = state
		if al.archiveDue(p) != 0 {
			t.Errorf("scheduled in %s", state)
		}
	}
}

// Exercise the same sparse DueWork record used by the scheduled sweep.
func testAutoArchive(t *testing.T, a *app, request func(string, string, string, int, ...*http.Cookie) *httptest.ResponseRecorder, run func(string, string), space, albumURL, sp, al string) {
	t.Helper()
	ctx := t.Context()
	read := func() album {
		r, err := get[album](ctx, a, sp, al)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	schedule := func() archiveSchedule {
		s, err := a.archiveSchedule(ctx, sp)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	save := func(items ...item) {
		if err := a.save(ctx, items...); err != nil {
			t.Fatal(err)
		}
	}
	const enable = "action=auto-archive&mode=custom&days=30&class=GLACIER_IR"
	request(space, "action=auto-archive&mode=inherit", "owner", 400)
	request(space, "action=auto-archive&mode=custom&days=31&class=GLACIER", "owner", 400)
	request(albumURL, "action=auto-archive&mode=custom&days=30&class=STANDARD", "owner", 400)
	r := read()
	if r.LastMediaChangeAt == 0 {
		t.Fatal("successful upload did not record media activity")
	}
	old := now() - 31*daySeconds
	r.LastMediaChangeAt = old
	save(r)
	request(space, enable, "owner", 303)
	rule := request(space, enable+"&inline=1", "owner", 200).Body.String()
	if !strings.Contains(rule, "30 days · Glacier Instant Retrieval") || strings.Contains(rule, "<html") {
		t.Fatal("expected saved space rule fragment")
	}
	run(sp, autoArchiveKey)
	s := schedule()
	if read().State != stateHot || s.Policy.Since <= old || s.Due <= now() {
		t.Fatal("existing album archived too early", s)
	}
	if !strings.Contains(request(albumURL, "", "owner", 200).Body.String(), "data-archive-date") {
		t.Fatal("missing archive date")
	}
	rule = request(albumURL, "action=auto-archive&mode=off&inline=1", "owner", 200).Body.String()
	if !strings.Contains(rule, "rule-status") || strings.Contains(rule, "data-archive-date") {
		t.Fatal("disabled rule should remove schedule")
	}
	s = schedule()
	s.Policy.Since = old
	empty := album{task: task{metadata: metadata{PK: sp, SK: "A-auto-empty"}, Space: sp, State: stateHot}}
	save(s, empty)
	run(sp, autoArchiveKey)
	empty, err := get[album](ctx, a, sp, empty.SK)
	if err != nil || empty.State != stateHot {
		t.Fatal("empty album must remain active", err, empty)
	}
	empty.remove = true
	save(empty)
	if read().State != stateHot {
		t.Fatal("ignored opt-out")
	}
	rule = request(albumURL, "action=auto-archive&mode=inherit&inline=1", "owner", 200).Body.String()
	if !strings.Contains(rule, "data-archive-date") || !strings.Contains(rule, "Use space settings · 30 days") {
		t.Fatal("missing inherited schedule", rule)
	}
	run(sp, autoArchiveKey)
	if read().State != stateHot {
		t.Fatal("inheritance backdated")
	}
	request(space, "action=auto-archive&mode=off", "owner", 303)
	request(albumURL, enable, "owner", 303)
	r = read()
	r.Auto.Since = old
	save(r)
	// Simulate a late upload on a later page without creating any S3 objects.
	pending := mediaItem{task: task{metadata: metadata{PK: al, SK: "M-000"}, Space: sp, State: stateUploading}}
	items := []item{pending}
	for i := range 48 {
		items = append(items, mediaItem{task: task{metadata: metadata{PK: al, SK: fmt.Sprintf("M-zz%d", i)}, State: stateDeleted}})
	}
	save(items...)
	// A checkpoint from before the album changed would skip the new upload.
	s = schedule()
	s.Checking, s.AlbumRev = al, r.Rev
	s.MediaAfter, s.Found = pending.SK, true
	save(s)
	run(sp, autoArchiveKey)
	if read().State != stateHot || schedule().Due <= now() {
		t.Fatal("pending upload did not postpone archive")
	}
	pending.Rev = 1
	pending.remove = true
	s = schedule()
	s.Due = now()
	r = read()
	r.LastMediaChangeAt = now()
	items[0] = pending
	for i := 1; i < len(items); i++ {
		m := items[i].(mediaItem)
		m.Rev, m.remove = 1, true
		items[i] = m
	}
	save(append(items, s, r)...)
	run(sp, autoArchiveKey)
	if read().State != stateHot || read().archiveDue(schedule().Policy) != r.LastMediaChangeAt+30*daySeconds {
		t.Fatal("new media activity did not postpone a due job")
	}
	r = read()
	r.LastMediaChangeAt = old
	s = schedule()
	s.Due = now()
	save(r, s)
	run(sp, autoArchiveKey)
	if read().State != stateArchiving || read().ArchiveClass != storage.ClassInstant {
		t.Fatal("did not schedule Instant Retrieval", read())
	}
	run(sp, al)
	if read().State != stateGlacier {
		t.Fatal("automatic transition failed")
	}
	request(albumURL, "action=restore", "owner", 303)
	run(sp, al)
	s = schedule()
	s.Due = now()
	save(s)
	run(sp, autoArchiveKey)
	if read().State != stateHot || read().LastMediaChangeAt <= old {
		t.Fatal("restored album immediately archived")
	}
	request(albumURL, "action=auto-archive&mode=inherit", "owner", 303)
	run(sp, autoArchiveKey)
	if schedule().Work != "" {
		t.Fatal("disabled schedule should stop")
	}
}
