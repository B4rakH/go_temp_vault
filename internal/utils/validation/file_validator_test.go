package validation

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func TestValidateFile_Allowed(t *testing.T) {
	tests := []struct {
		filename string
		mime     string
	}{
		{"document.pdf", "application/pdf"},
		{"notes.txt", "text/plain; charset=utf-8"},
		{"photo.png", "image/png"},
		{"archive.zip", "application/zip"},
		{"config.json", "application/json"},
		{"data.csv", "text/csv"},
		{"server.pem", "text/plain"},
		{"script.py", "text/plain"},
	}

	for _, tt := range tests {
		t.Run(tt.filename, func(t *testing.T) {
			err := ValidateFile(tt.filename, tt.mime)
			assert.NoError(t, err)
		})
	}
}

func TestValidateFile_BlockedExtensions(t *testing.T) {
	blockedFiles := []string{
		"virus.exe",
		"setup.EXE",
		"hack.bat",
		"script.cmd",
		"payload.dll",
		"installer.msi",
		"screensaver.scr",
		"exploit.vbs",
		"lib.so",
		"mac.dylib",
	}

	for _, file := range blockedFiles {
		t.Run(file, func(t *testing.T) {
			err := ValidateFile(file, "application/octet-stream")
			assert.Error(t, err)
			assert.Contains(t, err.Error(), "not allowed for security reasons")
		})
	}
}

func TestValidateFile_DisguisedExecutables(t *testing.T) {
	// A file named harmless.pdf or photo.jpg but whose magic bytes identify as executable
	tests := []struct {
		filename string
		mime     string
	}{
		{"report.pdf", "application/x-dosexec"},
		{"photo.png", "application/x-executable"},
		{"document.docx", "application/x-mach-binary"},
		{"music.mp3", "application/x-msdownload"},
	}

	for _, tt := range tests {
		t.Run(tt.filename, func(t *testing.T) {
			err := ValidateFile(tt.filename, tt.mime)
			assert.Error(t, err)
			assert.Contains(t, err.Error(), "detected file format")
		})
	}
}

func TestSanitizeFilename(t *testing.T) {
	assert.Equal(t, "document.pdf", SanitizeFilename("document.pdf"))
	assert.Equal(t, "passwd", SanitizeFilename("../../../etc/passwd"))
	assert.Equal(t, "malicious.txt", SanitizeFilename("some\r\nfolder/malicious.txt"))
	assert.Equal(t, "secret_file", SanitizeFilename(""))
}

func TestSanitizeFilename_LongNamesAreCapped(t *testing.T) {
	long := strings.Repeat("a", 1000) + ".pdf"
	got := SanitizeFilename(long)
	assert.LessOrEqual(t, len(got), 255)
	assert.True(t, strings.HasSuffix(got, ".pdf"), "extension must be kept, got %q", got)

	// Cutting must not split a multi-byte character.
	multiByte := strings.Repeat("ş", 300) + ".txt" // "ş" is 2 bytes in UTF-8
	got = SanitizeFilename(multiByte)
	assert.LessOrEqual(t, len(got), 255)
	assert.True(t, utf8.ValidString(got), "result must be valid UTF-8")
	assert.True(t, strings.HasSuffix(got, ".txt"))
}
