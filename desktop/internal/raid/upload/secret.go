package upload

// SealSecret and OpenSecret protect another site's login the way the guild
// site link is protected: readable by this Windows user only. Where Windows
// protection is unavailable the bytes pass through, and file mode guards them.
func SealSecret(data []byte) ([]byte, error) {
	if c := platformTokenCodec(); c.encrypted {
		return c.seal(data)
	}
	return data, nil
}

func OpenSecret(data []byte) ([]byte, error) {
	if c := platformTokenCodec(); c.encrypted {
		return c.open(data)
	}
	return data, nil
}
