package reauthruntimez

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractTarGzRejectsTraversalAndSymlinks(t *testing.T) {
	makeTar := func(hdr *tar.Header, body string) []byte {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		if hdr.Typeflag == tar.TypeReg {
			hdr.Size = int64(len(body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if hdr.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(body)); err != nil {
				t.Fatal(err)
			}
		}
		_ = tw.Close()
		_ = gz.Close()
		return buf.Bytes()
	}

	dir := t.TempDir()
	// Valid file succeeds.
	valid := makeTar(&tar.Header{Name: "bin/worker.py", Mode: 0755, Typeflag: tar.TypeReg}, "print('ok')\n")
	if err := extractTarGz(valid, dir); err != nil {
		t.Fatalf("expected valid tar.gz to extract, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bin", "worker.py")); err != nil {
		t.Fatalf("expected extracted file to exist: %v", err)
	}

	// Path traversal fails.
	badPath := makeTar(&tar.Header{Name: "../escape.txt", Mode: 0644, Typeflag: tar.TypeReg}, "evil")
	if err := extractTarGz(badPath, t.TempDir()); err == nil {
		t.Fatalf("expected traversal path to be rejected")
	}

	// Symlink fails.
	symlink := makeTar(&tar.Header{Name: "link", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink}, "")
	if err := extractTarGz(symlink, t.TempDir()); err == nil {
		t.Fatalf("expected symlink entry to be rejected")
	}
}
