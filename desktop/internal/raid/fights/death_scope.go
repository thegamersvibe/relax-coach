package fights

// Keep one timestamp and membership bit per real player death, never its event
// or actors. Membership is recorded before index mode discards fight events;
// a boss's inclusive tail belongs to its events, not its display EndMs.
type playerDeathPosition struct {
	at      int64
	inFight bool
	run     int // number of the run being read when its line came
}

// Final spans matter: a pending exit may resume, an empty visit emits no run,
// and file-order timestamps need not be monotonic. Classify only after EOF.
// kept gives each flushed run's index in Runs (-1: no fight). A death no pull
// read but stamped inside one of its run's pulls is that run's LostDeaths.
func (r *Result) countPlayerDeaths(deaths []playerDeathPosition, kept []int) {
	for _, death := range deaths {
		if !death.inFight && death.run < len(kept) && kept[death.run] >= 0 {
			run := &r.Runs[kept[death.run]]
			for _, f := range run.Fights {
				if death.at >= f.StartMs && death.at <= f.EndMs {
					run.LostDeaths++
					break
				}
			}
		}
		inRun := false
		for _, run := range r.Runs {
			if death.at >= run.StartMs && death.at <= run.EndMs {
				inRun = true
				break
			}
		}
		if !inRun {
			r.PlayerDeathsOutsideRuns++
		} else if !death.inFight {
			r.PlayerDeathsInRunsWithoutFight++
		}
	}
}
