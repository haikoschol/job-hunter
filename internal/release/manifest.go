package release

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
)

var CommitPattern = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
var TagPattern = regexp.MustCompile(`^jh-[0-9a-f]{12}$`)
var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Compatibility struct {
	Minimum uint `json:"minimum"`
	Maximum uint `json:"maximum"`
}

func (c Compatibility) Supports(version uint) bool {
	return version >= c.Minimum && version <= c.Maximum
}

type Manifest struct {
	Commit        string            `json:"commit"`
	Schema        uint              `json:"schema"`
	Compatibility Compatibility     `json:"compatibility"`
	Migrations    map[string]string `json:"migrations"`
}

func (m Manifest) Validate() error {
	if !CommitPattern.MatchString(m.Commit) || m.Schema == 0 || m.Compatibility.Minimum == 0 || !m.Compatibility.Supports(m.Schema) {
		return errors.New("invalid release commit or schema compatibility")
	}
	if len(m.Migrations) == 0 || len(m.Migrations) > 1000 {
		return errors.New("invalid migration history")
	}
	for key, digest := range m.Migrations {
		version, err := strconv.ParseUint(key, 10, 64)
		if err != nil || version == 0 || version > uint64(m.Schema) || !digestPattern.MatchString(digest) {
			return errors.New("invalid migration history entry")
		}
	}
	if _, ok := m.Migrations[strconv.FormatUint(uint64(m.Schema), 10)]; !ok {
		return errors.New("target schema is missing from migration history")
	}
	return nil
}

func ReadManifest(path string) (Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return Manifest{}, err
	}
	defer func() { _ = f.Close() }()
	return DecodeManifest(f)
}

func DecodeManifest(r io.Reader) (Manifest, error) {
	var m Manifest
	d := json.NewDecoder(io.LimitReader(r, 256*1024))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return m, errors.New("invalid release manifest")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return m, errors.New("unexpected data after release manifest")
	}
	return m, m.Validate()
}

func (m Manifest) AllowsUpdate(next Manifest) error {
	if next.Schema < m.Schema || !m.Compatibility.Supports(next.Schema) {
		return errors.New("update needs a separately reviewed database compatibility rollout")
	}
	for version, digest := range m.Migrations {
		if next.Migrations[version] != digest {
			return errors.New("an existing migration was changed or removed")
		}
	}
	return nil
}
