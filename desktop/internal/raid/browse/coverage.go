package browse

func addCoverageMetadata(player object, row publishedPlayer) {
	if len(row.ExcludedParts) > 0 {
		parts := []any{}
		for _, p := range row.ExcludedParts {
			parts = append(parts, p)
		}
		player["excludedParts"] = parts
	}
	if row.Night.UnrankedReason != "" {
		player["unrankedReason"] = row.Night.UnrankedReason
	}
}
