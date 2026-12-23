package agent

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

const stateFile = "state.json"

// state is what the agent must remember. It contains private keys.
type state struct {
	URL      string `json:"url"`
	ServerID int64  `json:"server_id"`
	Key      []byte `json:"key"`
	// NextKey exists between creating a new key and first signing in with it.
	NextKey []byte `json:"next_key,omitempty"`
}

func loadState(dir string) (state, error) {
	var s state
	data, err := os.ReadFile(filepath.Join(dir, stateFile))
	if errors.Is(err, os.ErrNotExist) {
		return s, errors.New("this server is not enrolled; run: simplepanel-agent enroll")
	} else if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, err
	}
	if len(s.Key) != ed25519.PrivateKeySize || (s.NextKey != nil && len(s.NextKey) != ed25519.PrivateKeySize) {
		return s, errors.New("the agent state file is damaged; enroll again")
	}
	return s, nil
}

// save replaces the file in one step, so a crash leaves the old or new state.
func (s state) save(dir string) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".state-*") // created with mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // fails harmlessly after the rename
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, stateFile))
}
