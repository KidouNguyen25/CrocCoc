package transfer

import (
	"context"
	"path/filepath"
	"strings"
)

type DropSource struct {
	Path string `json:"path"`
	Name string `json:"name"`
	IsDirectory bool `json:"isDirectory"`
	Size float64 `json:"size"`
}

// InspectDroppedSources provides a provisional preview only. StartSend must
// still acquire native read leases and independently validate the source tree.
func InspectDroppedSources(paths []string) ([]DropSource, error) {
	if len(paths) == 0 || len(paths) > MaxManifestEntries {
		return nil, ErrInvalidInput
	}
	unique := make([]string, 0, len(paths))
	seenPaths, seenRoots := map[string]bool{}, map[string]bool{}
	for _, path := range paths {
		if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
			return nil, ErrInvalidInput
		}
		path = filepath.Clean(path)
		key, root := strings.ToLower(path), strings.ToLower(filepath.Base(path))
		if seenPaths[key] || seenRoots[root] {
			continue
		}
		seenPaths[key], seenRoots[root] = true, true
		unique = append(unique, path)
	}
	ctx,cancel:=context.WithTimeout(context.Background(),PreparationTimeout)
	defer cancel()
	entries, err := InspectSendSourcesContext(ctx,unique)
	if err != nil {
		return nil, err
	}
	type summary struct {
		dir bool
		size int64
	}
	roots := map[string]summary{}
	for _, entry := range entries {
		root, _, child := strings.Cut(entry.Path, "/")
		s := roots[root]
		if !child {
			s.dir = entry.Directory
		}
		s.size += entry.SizeBytes
		roots[root] = s
	}
	result := make([]DropSource, 0, len(unique))
	for _, path := range unique {
		name := filepath.Base(path)
		s, ok := roots[name]
		if !ok {
			return nil, ErrSourceUnavailable
		}
		result = append(result, DropSource{Path:path, Name:name, IsDirectory:s.dir, Size:float64(s.size)})
	}
	return result, nil
}