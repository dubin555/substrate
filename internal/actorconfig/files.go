// Copyright 2026 The Agent Substrate Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package actorconfig defines the format of projected configuration files.
package actorconfig

import (
	"errors"
	"strings"

	"go.ate.dev/substrate/internal/volumepath"
)

const (
	MaxBytes     = 16 << 10
	MaxItems     = 16
	ManifestName = ".ate-config.json"
)

// ValidateFiles checks the full expansion, including any repeated values.
func ValidateFiles(files map[string]string) error {
	if len(files) == 0 || len(files) > MaxItems {
		return errors.New("expected 1 to 16 configuration files")
	}
	size := 0
	for path, content := range files {
		if err := volumepath.ValidateProjected(path); err != nil {
			return err
		}
		if len(path) > 255 {
			return errors.New("configuration path exceeds 255 bytes")
		}
		for part := range strings.SplitSeq(path, "/") {
			if len(part) > 250 {
				return errors.New("file name exceeds 250 bytes including space for the temporary suffix")
			}
			if part == ManifestName || (strings.HasPrefix(part, ".") && strings.HasSuffix(part, ".tmp")) {
				return errors.New("configuration path conflicts with manifest or temporary file")
			}
		}
		for prefix, _, ok := strings.Cut(path, "/"); ok; {
			if _, exists := files[prefix]; exists {
				return errors.New("configuration path is an ancestor of another file")
			}
			head, _, hasMore := strings.Cut(path[len(prefix)+1:], "/")
			prefix += "/" + head
			ok = hasMore
		}
		size += len(content)
		if size > MaxBytes {
			return errors.New("projected configuration exceeds 16 KiB")
		}
	}
	return nil
}
