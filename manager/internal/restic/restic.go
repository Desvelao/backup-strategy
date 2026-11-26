// Package restic wraps the restic command line for read operations.
package restic

import (
	"encoding/json"
	"sort"
	"time"

	"backupmgr/internal/system"
)

type Snapshot struct {
	ID       string    `json:"short_id"`
	Time     time.Time `json:"time"`
	Hostname string    `json:"hostname"`
	Paths    []string  `json:"paths"`
	Tags     []string  `json:"tags"`
}

// RepoArgs are the flags selecting a repository.
func RepoArgs(repo, passwordFile string) []string {
	return []string{"--repo", repo, "--password-file", passwordFile}
}

// Snapshots lists snapshots, oldest first.
func Snapshots(cmd system.Commander, repo, passwordFile string) ([]Snapshot, error) {
	args := append(RepoArgs(repo, passwordFile), "snapshots", "--json")
	out, err := cmd.Output("restic", args...)
	if err != nil {
		return nil, err
	}
	var snaps []Snapshot
	if err := json.Unmarshal(out, &snaps); err != nil {
		return nil, err
	}
	sort.Slice(snaps, func(i, j int) bool { return snaps[i].Time.Before(snaps[j].Time) })
	return snaps, nil
}
