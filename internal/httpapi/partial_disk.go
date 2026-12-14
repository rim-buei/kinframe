package httpapi

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// Only the app process owns this private directory, outside the object tree.
type checkpoint struct {
	Account, Album, Key, Type string
	Offset, Total             int64
	Expires                   time.Time
}

func (u *partialUpload) save(id uploadID, offset int64) error {
	if !u.persistent {
		return nil
	}
	if err := u.file.Sync(); err != nil {
		return err
	}
	state := checkpoint{id.account, id.album, id.key, u.contentType, offset, u.total, time.Now().Add(chunkLifetime)}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	path := u.file.Name() + ".json"
	f, err := os.OpenFile(path+".new", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(path + ".new")
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

func (u *partialUpload) discard() error {
	if u.expires != nil {
		u.expires.Stop()
	}
	err := u.file.Close()
	if u.persistent {
		path := u.file.Name()
		if e := os.Remove(path + ".json"); e != nil && !os.IsNotExist(e) {
			err = errors.Join(err, e)
		}
		err = errors.Join(err, os.Remove(path))
	}
	return err
}

func (c *chunkStore) load(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	c.dir = dir
	c.uploads = make(map[uploadID]*partialUpload)
	c.mu.Lock()
	defer c.mu.Unlock()
	pattern := regexp.MustCompile(`^kinframe-partial-[0-9]+$`)
	for _, entry := range entries {
		name := entry.Name()
		if !pattern.MatchString(name) || !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, name)
		if err := root.Remove(name + ".json.new"); err != nil && !os.IsNotExist(err) {
			return err
		}
		data, err := root.ReadFile(name + ".json")
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		var state checkpoint
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if json.Unmarshal(data, &state) != nil || state.Offset <= 0 || state.Offset%chunkSize != 0 || state.Offset >= state.Total || state.Offset > info.Size() || !state.Expires.After(time.Now()) {
			if err := root.Remove(name + ".json"); err != nil && !os.IsNotExist(err) {
				return err
			}
			if err := root.Remove(name); err != nil {
				return err
			}
			continue
		}
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			return err
		}
		// Ignore bytes written after the last successful checkpoint.
		if err = f.Truncate(state.Offset); err != nil {
			f.Close()
			return err
		}
		id := uploadID{state.Account, state.Album, state.Key}
		u := &partialUpload{file: f, persistent: true, total: state.Total, offset: state.Offset, contentType: state.Type}
		c.uploads[id] = u
		c.schedule(id, u, time.Until(state.Expires))
	}
	return nil
}
