//go:build e2e

// Test builds only (go build -tags e2e, or GOFLAGS=-tags=e2e mygo dev): links the
// automation plugin, which listens on the socket named by MYGO_AUTOMATION,
// and lets JINGHUA_DATA move the app's data and cache directories, so tests do not touch
// the user's own list of folders, and keeps API keys in memory, not in the
// user's keychain. JINGHUA_PICK is the folder picked whenever
// the app asks for folders, in place of the system's dialog.
package main

import (
	"context"
	"os"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/plugins/automation"
)

func init() {
	if dir := os.Getenv("JINGHUA_DATA"); dir != "" {
		mygo.App.SetPath(mygo.PathUserData, dir)
		mygo.App.SetPath(mygo.PathCache, filepath.Join(dir, "cache"))
		secrets = &memorySecrets{}
		// Leave the user's clipboard alone during e2e tests, and record the
		// last copied text in the temp data dir for assertions.
		copyText = func(text string) {
			_ = os.WriteFile(filepath.Join(dir, "clipboard.txt"), []byte(text), 0o600)
		}
	}
	if dir := os.Getenv("JINGHUA_PICK"); dir != "" {
		pickFolders = func(context.Context) ([]string, error) { return []string{dir}, nil }
	}
	if target := os.Getenv("JINGHUA_SAVE"); target != "" {
		saveWorkflowFile = func(context.Context, string) (string, error) { return target, nil }
	}
}

type memorySecrets struct{ values sync.Map }

func (m *memorySecrets) Get(key string) ([]byte, error) {
	v, ok := m.values.Load(key)
	if !ok {
		return nil, mygo.ErrSecretNotFound
	}
	return v.([]byte), nil
}

func (m *memorySecrets) Set(key string, value []byte) error {
	m.values.Store(key, value)
	return nil
}

func (m *memorySecrets) Delete(key string) error {
	m.values.Delete(key)
	return nil
}
