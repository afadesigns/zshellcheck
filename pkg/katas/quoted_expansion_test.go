// SPDX-License-Identifier: MIT
// Copyright the ZShellCheck contributors.
package katas

import "testing"

func TestQuotedGuardBoundaries(t *testing.T) {
	for _, tt := range []struct {
		word   string
		unsafe bool
	}{
		{`"${dir:?missing \} delimiter}"`, false},
		{`"${dir:?missing \} delimiter}/$name"`, true},
		{`"${dir:?missing \}"`, true},
		{`"${dir:?${why:-missing}"`, true},
		{`"${dir:?${why:-missing}}/${name:?}"`, false},
	} {
		if got := rmUnguardedQuotedParameter(tt.word); got != tt.unsafe {
			t.Errorf("rmUnguardedQuotedParameter(%q) = %t, want %t", tt.word, got, tt.unsafe)
		}
	}
}
