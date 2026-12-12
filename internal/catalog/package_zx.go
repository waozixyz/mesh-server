package catalog

const CurrentRevision = 2
const FirstNamedLegacyRevision = 28

func PackageZxFits(header []byte, wanted int64, namesHostApi bool) bool {
	if len(header) != 8 || header[0] != 90 || header[1] != 88 {
		return false
	}
	revision := ((int64(header[4]) | (int64(header[5]) << 8)) | (int64(header[6]) << 16)) | (int64(header[7]) << 24)
	if header[2] == 48 && header[3] == 50 {
		return revision == 2 && (wanted == 2 || (wanted == 0 && !namesHostApi))
	}
	if header[2] != 0 || header[3] != 0 || revision == 0 {
		return false
	}
	if wanted > 0 {
		return wanted != 2 && revision == wanted
	}
	return !namesHostApi || revision < 28
}
