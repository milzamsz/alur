package buildinfo

import "testing"

func TestGetNeverReturnsEmptyParts(t *testing.T) {
	i := Get()
	if i.Version == "" || i.Commit == "" || i.Go == "" {
		t.Fatalf("every part must have a value, got %+v", i)
	}
}

func TestLinkTimeValuesWin(t *testing.T) {
	Version, Commit = "2.0.0", "abc123"
	defer func() { Version, Commit = "", "" }()
	if i := Get(); i.Version != "2.0.0" || i.Commit != "abc123" {
		t.Fatalf("got %+v", i)
	}
}
