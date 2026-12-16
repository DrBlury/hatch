package scaffold

import (
	"fmt"
	"slices"

	"golang.org/x/mod/modfile"
)

// ParcelType selects the included ProtoJSON example. Store the choice in the
// recipe and qualify it at render time so forks can change Go module paths.
const (
	ParcelType      = "ParcelScan"
	parcelPackage   = "contracts/shipping/v1"
	ParcelProtoFile = parcelPackage + "/parcel.proto"
	ParcelGoFile    = parcelPackage + "/parcel.pb.go"
)

// ParcelSchema returns only the included example. A client handoff must
// never discover schema paths or copy comments from a service directory.
func ParcelSchema() ([]byte, error) {
	return templates.ReadFile("templates/parcel/parcel.proto")
}

func (p Project) ParcelContract() bool {
	return slices.ContainsFunc(p.Handlers, func(h Handler) bool { return h.ProtoType == ParcelType })
}

func (h Handler) parcelBinding(module string) Handler {
	if h.ProtoType == ParcelType {
		h.ProtoType = module + "/" + parcelPackage + "." + ParcelType
	}
	return h
}

// Only the first use creates files. Later handlers must see the same contract.
// Never replace a team's own schema or try to regenerate it by running a tool.
func (f Files) parcelInputs() (string, error) {
	module := modfile.ModulePath(f["go.mod"])
	if ValidateModule(module) != nil {
		return "", fmt.Errorf("read the service module from go.mod before adding ParcelScan")
	}
	if raw, exists := f[Manifest]; exists {
		p, err := DecodeProject(raw)
		if err != nil || p.Module != module {
			return "", fmt.Errorf("align the module in go.mod and hatch.yaml before adding ParcelScan")
		}
	}
	pair := []struct{ name, source string }{
		{ParcelProtoFile, "parcel.proto"},
		{ParcelGoFile, "parcel.pb.go.tmpl"},
	}
	for _, item := range pair {
		raw, err := templates.ReadFile("templates/parcel/" + item.source)
		if err != nil {
			return "", err
		}
		if current, found := f[item.name]; found {
			if !sameGeneratedText(current, raw) {
				return "", fmt.Errorf("%s differs from the ParcelScan sample, use --proto-type with your qualified Go type to keep your schema", item.name)
			}
			continue
		}
		if err := f.create(item.name, raw); err != nil {
			return "", err
		}
	}
	return module, nil
}
