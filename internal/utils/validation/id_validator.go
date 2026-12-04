package validation

import "github.com/google/uuid"

// IsValidID reports whether id is a secret ID in canonical form: a lowercase,
// hyphenated UUID such as "3f1c2b8e-9d4a-4f6b-8c2e-1a2b3c4d5e6f".
//
// uuid.Parse alone also accepts forms like "{...}" and "urn:uuid:...", so the parsed
// value must round-trip to exactly the same string. IDs are used to build file paths,
// so nothing else (dots, slashes, upper case) may get through.
func IsValidID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id
}
