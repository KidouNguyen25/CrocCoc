//go:build android && croc_no_tailcat

// Android host helpers. They are excluded from the Windows worker build, so the
// pinned Windows binary is unaffected.
package main

import (
	"encoding/json"
	"io"
	"os"

	"croccoc/backend/transfer"
)

type inspectResult struct {
	Status  string                   `json:"status"`
	Digest  string                   `json:"digest,omitempty"`
	Entries []transfer.ManifestEntry `json:"entries,omitempty"`
}

// `inspect` reads a JSON array of absolute paths from stdin and applies the
// same source rules and manifest digest as the desktop host. The app uses it
// before sending, and to verify a staging directory before publishing it.
func init() {
	if len(os.Args) != 2 || os.Args[1] != "inspect" {
		return
	}
	result := inspectResult{Status: "invalid_input"}
	var paths []string
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 1<<20)).Decode(&paths); err == nil {
		if entries, err := transfer.InspectSendSources(paths); err == nil {
			if digest, err := transfer.SendManifestDigest(entries); err == nil {
				result = inspectResult{Status: "ok", Digest: digest, Entries: entries}
			}
		}
	}
	code := 0
	if result.Status != "ok" {
		code = 1
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		code = 1
	}
	os.Exit(code)
}
