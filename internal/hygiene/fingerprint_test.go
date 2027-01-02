package hygiene

import "testing"

func TestComputeAlbumFingerprintNormalizesNFC(t *testing.T) {
	nfc := []TrackInput{
		{RelPath: "01 - Caf\u00e9.flac", SizeBytes: 1234, SHA256: "abc123"},
		{RelPath: "02 - \u304c.flac", SizeBytes: 5678, SHA256: "def456"},
	}
	nfd := []TrackInput{
		{RelPath: "02 - \u304b\u3099.flac", SizeBytes: 5678, SHA256: "def456"},
		{RelPath: "01 - Cafe\u0301.flac", SizeBytes: 1234, SHA256: "abc123"},
	}
	if gotNFC, gotNFD := ComputeAlbumFingerprint(nfc), ComputeAlbumFingerprint(nfd); gotNFC != gotNFD {
		t.Fatalf("NFC vs NFD fingerprint mismatch:\nNFC=%s\nNFD=%s", gotNFC, gotNFD)
	}
}
