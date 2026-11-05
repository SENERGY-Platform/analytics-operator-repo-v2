/*
 * Copyright 2025 InfAI (CC SES)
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
	"strings"
)

// ValidateOwner refuses an empty owner and one with surrounding whitespace: such a value would
// become a user id that no token carries.
func ValidateOwner(owner string) error {
	if owner == "" || strings.TrimSpace(owner) != owner {
		return fmt.Errorf("%w: owner must be a user id without surrounding whitespace", ErrInvalidInput)
	}
	return nil
}
