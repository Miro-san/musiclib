package localfs

import "golang.org/x/text/unicode/norm"

// NormalizeNFC converts s to Unicode Normalization Form C (NFC) so macOS APFS
// NFD filenames and Linux/NAS NFC filenames produce consistent target paths
// and avoid silent duplicate collisions.
func NormalizeNFC(s string) string {
	return norm.NFC.String(s)
}
