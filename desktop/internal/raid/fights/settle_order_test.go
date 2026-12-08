package fights

import (
	"io"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// A raid run (listed instance 43, group 10) where the order of the run-end
// role steps matters. Boss: alia (a warrior by cast) takes all boss melee and
// cato (a priest by cast) only heals, so cato's night role is healer. Trash:
// cato deals damage, heals nothing and takes 1 of 3 melee hits (33% >= 20%),
// so the share rule names her tank; her class cannot tank, so the share tank
// is refused (output role dps) and then the trash fight takes her healer night
// role. Settling after the night projection would overwrite healer with dps,
// and the Stream callback (settle, then project) would no longer equal the
// final result.
func settleOrderEvents() []model.Event {
	es := []model.Event{modeltest.At(1).Zone(43, "Synthetic Order Hall", 1).Build()}
	start, end := modeltest.Encounter(model.Encounter{ID: 320, Name: "Invented Order Boss", InstanceID: model.Some(43), Difficulty: 1, GroupSize: 10, FightMs: model.Some(1000), Success: model.Some(1)}, 1000, 2000)
	hit := func(at int64, src, dst model.Actor) model.Event {
		e := modeltest.At(at).Src(src).Dst(dst).Damage(100, -1).Build()
		e.InfoUnit, e.HPMax = dst.ID, model.Some(1000)
		return e
	}
	swing := func(at int64, src, dst model.Actor) model.Event {
		return modeltest.At(at).Src(src).Dst(dst).Damage(100, -1).Landed().Build()
	}
	es = append(es, start,
		model.Event{TimeMs: 1001, Kind: model.CastSuccess, Src: alia, SpellID: 1},
		model.Event{TimeMs: 1001, Kind: model.CastSuccess, Src: cato, SpellID: 8},
		hit(1002, alia, giant),
		swing(1003, giant, alia), swing(1004, giant, alia),
		modeltest.At(1005).Src(cato).Dst(alia).Heal(500, 0).Build(),
		end,
		hit(100000, alia, measuredKindBrute), hit(100001, cato, measuredKindBrute),
		swing(100002, measuredKindBrute, alia), swing(100003, measuredKindBrute, alia), swing(100004, measuredKindBrute, cato))
	return es
}

// The raid run's trash roles must be the same in the Stream callback (emit),
// in Stream's returned result (final) and in a one-pass Read: the refused
// share tank keeps her healer night role on trash.
func TestRefusedShareTankTrashNightRoleEmitEqualsFinal(t *testing.T) {
	es := settleOrderEvents()
	decode := func(_ io.Reader, emit func(model.Event)) error {
		for _, e := range es {
			emit(e)
		}
		return nil
	}
	p := measuredKindParams()
	var emitted []map[string]string
	streamed, err := Stream(strings.NewReader("synthetic"), decode, p, func(sf StreamedFight) error {
		roles := map[string]string{}
		for id, role := range sf.Fight.Roles {
			roles[id] = role
		}
		emitted = append(emitted, roles)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	read, err := Read(strings.NewReader("synthetic"), decode, p)
	if err != nil {
		t.Fatal(err)
	}
	final, once := only(t, streamed), only(t, read)
	if final.Kind != model.RunRaid || once.Kind != model.RunRaid {
		t.Fatalf("kinds final=%v read=%v, want raid", final.Kind, once.Kind)
	}
	if len(final.Fights) != 2 || len(once.Fights) != 2 || len(emitted) != 2 {
		t.Fatalf("fights final=%d read=%d emitted=%d, want 2", len(final.Fights), len(once.Fights), len(emitted))
	}
	if got := final.nightRoles[cato.ID]; got != "healer" {
		t.Fatalf("cato night role %q, want healer", got)
	}
	want := []map[string]string{
		{alia.ID: "tank", cato.ID: "healer"}, // boss
		{alia.ID: "tank", cato.ID: "healer"}, // trash: refused share tank keeps the night role
	}
	name := map[string]string{alia.ID: "alia (warrior)", cato.ID: "cato (priest, refused share tank)"}
	for i := range want {
		for _, id := range []string{alia.ID, cato.ID} {
			e, f, r := emitted[i][id], final.Fights[i].Roles[id], once.Fights[i].Roles[id]
			if e != f || f != r {
				t.Errorf("fight %d (boss=%v) %s: stream emit role %q, final role %q, Read role %q, want all equal", i, final.Fights[i].Boss, name[id], e, f, r)
			}
			if f != want[i][id] {
				t.Errorf("fight %d (boss=%v) %s: final role %q, want %q", i, final.Fights[i].Boss, name[id], f, want[i][id])
			}
		}
		if !sameRoles(emitted[i], final.Fights[i].Roles) || !sameRoles(final.Fights[i].Roles, once.Fights[i].Roles) {
			t.Errorf("fight %d roles: emit %v, final %v, Read %v", i, emitted[i], final.Fights[i].Roles, once.Fights[i].Roles)
		}
	}
}
