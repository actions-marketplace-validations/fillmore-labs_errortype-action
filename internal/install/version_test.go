// Copyright 2026 Oliver Eikemeier. All Rights Reserved.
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
//
// SPDX-License-Identifier: Apache-2.0

package install

import "testing"

func TestIsReleaseTag(t *testing.T) {
	t.Parallel()

	for _, v := range [...]string{"v0.0.14", "v1.2.3-rc.1", "v1.2.3+meta"} {
		if !isReleaseTag(v) {
			t.Errorf("isReleaseTag(%q) = false, want true", v)
		}
	}

	for _, v := range [...]string{
		"latest", "main", "0.0.14", "v01.2.3", "v1.2",
		"v0.0.15-0.20261201120000-abcdefabcdef",
		"v0.0.0-20261201120000-abcdefabcdef", `v1.0.0-"$(id)"`,
	} {
		if isReleaseTag(v) {
			t.Errorf("isReleaseTag(%q) = true, want false", v)
		}
	}
}
