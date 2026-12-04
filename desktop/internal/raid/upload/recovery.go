package upload

// Compare raw identity, not the filename or the night JSON encoding.
func sameRaw(a, b RawInput) bool {
	_, left, _, le := metadata(a.Nights)
	_, right, _, re := metadata(b.Nights)
	return le == nil && re == nil && left.SHA256 == right.SHA256
}

func mergeNights(old, next []NightFile) []NightFile {
	out := append([]NightFile(nil), old...)
	for _, night := range next {
		found := false
		for i := range out {
			if out[i].Name == night.Name {
				out[i] = night
				found = true
				break
			}
		}
		if !found {
			out = append(out, night)
		}
	}
	return out
}
