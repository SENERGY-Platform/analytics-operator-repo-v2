/*
 * Copyright 2026 InfAI (CC SES)
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package lib

import (
	"fmt"
	"regexp"
	"strings"
)

// The limits are GitHub's: an owner is at most 39 characters of letters, digits and hyphens,
// a repository name uses letters, digits, dots, hyphens and underscores.
var sourceRepositoryPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/[A-Za-z0-9._-]{1,100}$`)

// ValidateSourceRepository accepts an empty value, meaning no source repository, or a GitHub
// repository written owner/repo. GitHub refuses . and .. as repository names, which the
// pattern alone would let through.
func ValidateSourceRepository(repository string) error {
	if repository == "" {
		return nil
	}
	if _, name, _ := strings.Cut(repository, "/"); sourceRepositoryPattern.MatchString(repository) && name != "." && name != ".." {
		return nil
	}
	return fmt.Errorf("%w: source_repository must look like owner/repo, for example SENERGY-Platform/automatic_heating", ErrInvalidInput)
}
