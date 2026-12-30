package reauthruntimez

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func extractTarGz(archive []byte, dst string) error {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()

	tr := tar.NewReader(gz)
	var written int64
	cleanDst := filepath.Clean(dst) + string(os.PathSeparator)

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(hdr.Name)
		if name == "." || name == "" {
			continue
		}
		if strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			return errors.New("unsafe archive path")
		}
		target := filepath.Join(dst, name)
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), cleanDst) && filepath.Clean(target) != filepath.Clean(dst) {
			return errors.New("archive path escapes root")
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, os.FileMode(hdr.Mode)&0755|0700); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size < 0 || written+hdr.Size > maxExtractedBytes {
				return errors.New("archive exceeds extracted size limit")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0755
			if mode == 0 {
				mode = 0644
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			n, copyErr := io.Copy(f, io.LimitReader(tr, maxExtractedBytes-written+1))
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			written += n
			if written > maxExtractedBytes {
				return errors.New("archive exceeds extracted size limit")
			}
		default:
			// Disallow symlinks/hardlinks/device nodes in downloaded runtime bundles.
			return errors.New("unsupported archive entry type")
		}
	}
}
