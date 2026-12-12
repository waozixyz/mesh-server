package catalog

import "encoding/binary"

const CurrentRevision = 2
const FirstNamedLegacyRevision = 28

// PackageZxFits checks the image family as well as the revision. A .zx
// extension alone never establishes that a client can load a ZX02 image.
func PackageZxFits(header []byte, wanted int64, namesHostAPI bool) bool {
	if len(header) != 8 {
		return false
	}
	revision := int64(binary.LittleEndian.Uint32(header[4:]))
	switch string(header[:4]) {
	case "ZX02":
		return revision == CurrentRevision && wanted == CurrentRevision
	case "ZX\x00\x00":
		if revision == 0 || wanted == CurrentRevision {
			return false
		}
		if wanted > 0 {
			return revision == wanted
		}
		return !namesHostAPI || revision < FirstNamedLegacyRevision
	default:
		return false
	}
}
