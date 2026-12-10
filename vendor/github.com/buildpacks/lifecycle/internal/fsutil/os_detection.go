package fsutil

import (
	"os"
	"strings"
	"sync"

	"github.com/buildpacks/lifecycle/log"
)

type OSInfo struct {
	Name    string
	Version string
}

type Detector interface {
	HasSystemdFile() bool
	ReadSystemdFile() (string, error)
	GetInfo(osReleaseContents string) OSInfo
	StoredInfo() *OSInfo
	InfoOnce(logger log.Logger)
}

// DefaultDetector implements Detector
type DefaultDetector struct {
	info *OSInfo
	once sync.Once
}

// HasSystemdFile returns true if /etc/os-release exists with contents
func (d *DefaultDetector) HasSystemdFile() bool {
	finfo, err := os.Stat("/etc/os-release")
	if err != nil {
		return false
	}
	return !finfo.IsDir() && finfo.Size() > 0
}

// ReadSystemdFile returns the contents of /etc/os-release
func (d *DefaultDetector) ReadSystemdFile() (string, error) {
	bs, err := os.ReadFile("/etc/os-release")
	return string(bs), err
}

// GetInfo returns the OS distribution name and version from the contents of /etc/os-release
func (d *DefaultDetector) GetInfo(osReleaseContents string) OSInfo {
	ret := OSInfo{}
	lines := strings.SplitSeq(osReleaseContents, "\n")
	for line := range lines {
		// os-release is described as a CSV file with "=" as the separator char, but it's also a key-value pairs file.
		// Cut at the first separator, so a value containing "=" survives and a line without one is skipped
		// rather than indexed.
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue // not a key-value pair; comments and blank lines land here too
		}
		toTrim := "\"' " // we'll strip these chars (runes) from the string. What's a parser, really?
		switch key {
		case "ID":
			ret.Name = strings.Trim(value, toTrim)
		case "VERSION_ID":
			ret.Version = strings.Trim(value, toTrim)
		}
		if len(ret.Name) > 0 && len(ret.Version) > 0 {
			break
		}
	}
	d.info = &ret // store for future use
	return ret
}

// StoredInfo returns any OSInfo found during the last call to GetInfo
func (d *DefaultDetector) StoredInfo() *OSInfo {
	return d.info
}

// InfoOnce logs an info message to the provided logger, but only once in the lifetime of the receiving DefaultDetector.
func (d *DefaultDetector) InfoOnce(logger log.Logger) {
	d.once.Do(func() {
		logger.Info("target distro name/version labels not found, reading /etc/os-release file")
	})
}
