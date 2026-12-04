package browse

import (
	"regexp"
	"sort"
)

var fightIDPattern = regexp.MustCompile(`^(?:[a-f0-9]{64}(?::[1-9][0-9]{0,9})?|start:[1-9][0-9]{0,9})$`)

func selectFights(fights []publishedFight) (map[string]bool, error) {
	selected := map[string]bool{}
	trash := []publishedFight{}
	for _, f := range fights {
		if f.Type == "boss" {
			selected[f.ID] = true
		} else {
			trash = append(trash, f)
		}
	}
	if len(selected) > 400 {
		return nil, ErrLimit
	}
	sort.SliceStable(trash, func(i, j int) bool {
		var a, b int64
		if trash[i].DurationMs != nil {
			a = *trash[i].DurationMs
		}
		if trash[j].DurationMs != nil {
			b = *trash[j].DurationMs
		}
		return a > b
	})
	for _, f := range trash {
		if len(selected) == 400 {
			break
		}
		selected[f.ID] = true
	}
	return selected, nil
}
func boundedPart(doc document, name string, value object, degrade bool, bounds budgets) (Part, Digest, error) {
	for stage := 0; stage < 3; stage++ {
		part, digest, err := makePart(doc, name, value)
		if err != nil {
			return Part{}, Digest{}, err
		}
		if len(part.JSON) <= bounds.SliceBytes && len(part.Gzip) <= bounds.SliceBytes {
			return part, digest, nil
		}
		if !degrade || stage == 2 {
			break
		}
		if stage == 0 {
			value["playerBucketMs"] = value["playerBucketMs"].(int64) * 2
			for _, row := range value["players"].([]any) {
				series := row.(object)["series"].(object)
				for _, metric := range metricNames {
					pairs := series[metric].([]any)
					out := []any{}
					for i := 0; i < len(pairs); i += 2 {
						bucket := pairs[i].(int) / 2
						amount := pairs[i+1].(int64)
						if len(out) > 0 && out[len(out)-2].(int) == bucket {
							out[len(out)-1] = out[len(out)-1].(int64) + amount
						} else {
							out = append(out, bucket, amount)
						}
					}
					series[metric] = out
				}
			}
		} else {
			for _, row := range value["players"].([]any) {
				row.(object)["series"].(object)["damageTaken"] = nil
			}
		}
	}
	return Part{}, Digest{}, ErrLimit
}
