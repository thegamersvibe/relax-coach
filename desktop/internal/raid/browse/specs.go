package browse

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

// These format-2 additions are gated separately from the site's currently
// shipped strict base schema. Validate each new value with its existing enum;
// never relax base validation to carry an extension the reader has not shipped.
func appendNightSpecs(value object, doc document, roster []model.Actor) error {
	rows := value["players"].([]any)
	for i, a := range roster {
		specs, seen := []any{}, map[string]bool{}
		for _, f := range doc.Fights {
			spec := doc.Players[a.Name].Fights[f.ID].SpecID
			if spec == nil {
				continue
			}
			if err := validateRule(wireRule{Ref: "spec"}, *spec, "browse.players.specs"); err != nil {
				return err
			}
			if !seen[*spec] {
				seen[*spec] = true
				specs = append(specs, *spec)
			}
		}
		rows[i].(object)["specs"] = specs
	}
	return nil
}
func appendFightSpecs(value object, doc document, id string, roster []model.Actor) error {
	for _, v := range value["players"].([]any) {
		row := v.(object)
		var spec any
		if index := row["player"]; index != nil {
			spec = ptr(doc.Players[roster[index.(int)].Name].Fights[id].SpecID)
		}
		if err := validateRule(wireRule{Ref: "spec", Nullable: true}, spec, "fight.players.spec"); err != nil {
			return err
		}
		row["spec"] = spec
		if index := row["player"]; index != nil {
			output := doc.Players[roster[index.(int)].Name].Fights[id].Parts.Output
			if output != nil {
				row["outputBaseline"] = ptr(output.Baseline)
				if output.BaselineEntries != nil {
					row["baselineEntries"] = *output.BaselineEntries
				}
			}
		}
	}
	return nil
}
