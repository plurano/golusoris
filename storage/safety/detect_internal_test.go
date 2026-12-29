// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package safety

import (
	"bytes"
	"testing"

	"github.com/h2non/filetype"
)

// TestDetectBytes_KindOfAddedMatcher registers a matcher for a kind outside the seven family maps, as
// any importer of the shared filetype package can, and expects DetectBytes to report it as matched with
// an unknown category. It is not parallel: AddMatcher writes package state that Match reads.
func TestDetectBytes_KindOfAddedMatcher(t *testing.T) { //nolint:paralleltest // WHY: AddMatcher is not safe beside Match.
	magic := []byte("golusoris-added-matcher")
	kind := filetype.NewType("golusoris-added", "application/x-golusoris-added")
	filetype.AddMatcher(kind, func(buf []byte) bool { return bytes.HasPrefix(buf, magic) })

	got, err := DetectBytes(magic)
	if err != nil {
		t.Fatalf("DetectBytes: %v", err)
	}
	want := Detection{MIME: kind.MIME.Value, Extension: kind.Extension, Category: CategoryUnknown, Matched: true}
	if got != want {
		t.Fatalf("DetectBytes = %+v, want %+v", got, want)
	}
}
