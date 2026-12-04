package validation

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Blocked MIME types representing dangerous compiled binaries or executables.
var blockedMIMETypes = map[string]string{
	"application/x-dosexec":     "Windows executable / binary",
	"application/x-executable":  "Linux ELF executable",
	"application/x-mach-binary": "macOS Mach-O executable",
	"application/x-msdownload":  "Windows installer / executable",
}

// Blocked file extensions for dangerous script and binary formats.
var blockedExtensions = map[string]string{
	".exe":   "Windows executable",
	".dll":   "Dynamic link library",
	".bat":   "Batch script",
	".cmd":   "Command script",
	".msi":   "Windows installer package",
	".com":   "MS-DOS executable",
	".scr":   "Screensaver executable",
	".vbs":   "VBScript file",
	".pif":   "Program Information File",
	".so":    "Shared library",
	".dylib": "Mach-O dynamic library",
}

// ValidateFile inspects the filename and detected MIME type to ensure
// the upload is safe and not a dangerous executable or disguised malware.
func ValidateFile(filename, detectedMIME string) error {
	// 1. Sanitize and validate filename
	cleanName := filepath.Base(filename)
	if cleanName == "." || cleanName == "" {
		return errors.New("invalid or empty filename")
	}

	// 2. Check file extension against blocked extensions
	ext := strings.ToLower(filepath.Ext(cleanName))
	if desc, blocked := blockedExtensions[ext]; blocked {
		return fmt.Errorf("file type %q is not allowed for security reasons (%s)", ext, desc)
	}

	// 3. Check detected MIME type (magic bytes) against dangerous binary types
	// Stripping parameters like charset if present
	mimeBase := strings.ToLower(strings.TrimSpace(strings.Split(detectedMIME, ";")[0]))
	if desc, blocked := blockedMIMETypes[mimeBase]; blocked {
		return fmt.Errorf("detected file format (%s) is not allowed for security reasons", desc)
	}

	return nil
}

// SanitizeFilename cleans the filename to prevent header injection or directory traversal
// when setting the Content-Disposition header.
func SanitizeFilename(filename string) string {
	clean := filepath.Base(filename)
	// Strip carriage returns and newlines to prevent HTTP response splitting
	clean = strings.ReplaceAll(clean, "\r", "")
	clean = strings.ReplaceAll(clean, "\n", "")
	clean = strings.ReplaceAll(clean, "\"", "")
	clean = strings.TrimSpace(clean)
	if clean == "" || clean == "." {
		return "secret_file"
	}

	// Cap the length (most file systems allow 255 bytes) so a huge name cannot blow
	// up the Content-Disposition header. Keep a normal-looking extension.
	if len(clean) > maxFilenameBytes {
		ext := filepath.Ext(clean)
		if len(ext) > 16 {
			ext = ""
		}
		base := clean[:maxFilenameBytes-len(ext)]
		// The byte cut may split a multi-byte character; drop the broken tail.
		clean = strings.ToValidUTF8(base, "") + ext
	}
	return clean
}

// maxFilenameBytes is the longest filename kept, in bytes.
const maxFilenameBytes = 255
