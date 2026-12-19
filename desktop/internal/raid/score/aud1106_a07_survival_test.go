package score

import "testing"

func TestA07AbsorbIsOneRoll(t *testing.T) {
	miss, hit := w3Miss(w3Boss, w3Tank, "ABSORB"), w3Hit(w3Boss, w3Tank, true, false, 0)
	miss.Absorbed, hit.Absorbed = hit.Amount, hit.Amount
	hit.Amount.V = 0
	for _, dt := range []int64{-1, 0, 1, 2} {
		hit.TimeMs = 10
		miss.TimeMs = 10 + dt
		f := w3Fight(miss, hit, miss)
		want := int64(2)
		if dt == 2 {
			want = 3
		}
		if got := bossMelee(f, w3Tank.ID); got.swings != want || got.landed != 1 || got.critCrush != 1 || got.avoided != 0 {
			t.Errorf("dt=%d: %+v, want %d attempts, one landed crit", dt, got, want)
		}
	}
	miss.TimeMs = hit.TimeMs
	for _, which := range []string{"other amount", "other player", "other unit", "partial", "other miss"} {
		m, h := miss, hit
		switch which {
		case "other amount":
			m.Absorbed.V++
		case "other player":
			h.Dst = w3Other
		case "other unit":
			h.Src = w3Add
		case "partial":
			h.Amount.V = 1
		case "other miss":
			m.MissType = "PARRY"
		}
		got := bossMelee(w3Fight(m, h), w3Tank.ID)
		if got.swings != got.landed+1 {
			t.Errorf("%s lost a distinct miss: %+v", which, got)
		}
	}
}
