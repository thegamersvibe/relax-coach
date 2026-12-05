package browse

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestAurasClippingKeepsUsefulRowsAndEarliestTies(t *testing.T) {
	for _, priority := range []string{"longest", "most-sampled", "earliest"} {
		t.Run(priority, func(t *testing.T) {
			n, f := auraBudgetFight([]int{2001}, nil, 1)
			switch priority {
			case "longest":
				f.Events[len(f.Events)-1].TimeMs = f.StartMs + 20
			case "most-sampled":
				for i := 1; i < len(f.Events); i += 2 {
					f.Events[i].TimeMs = f.StartMs + 2
				}
				f.Events[len(f.Events)-1].TimeMs = f.StartMs + 1
				apply, remove := f.Events[len(f.Events)-2], f.Events[len(f.Events)-1]
				apply.TimeMs, remove.TimeMs = f.StartMs+2, f.StartMs+3
				f.Events = append(f.Events, apply, remove)
			case "earliest":
				for i := 0; i < len(f.Events)-2; i++ {
					f.Events[i].TimeMs += 2
				}
			}
			out, err := (Auras{}).Write(n, []model.Fight{f})
			if err != nil {
				t.Fatal(err)
			}
			v := out[0].Value
			if v["truncated"] != true || len(v["spells"].([]any)) != 2000 || len(v["players"].([]any)[0].(object)["auras"].([]any)) != 2000 {
				t.Fatal("wrong clipped counts")
			}
			spells := v["spells"].([]any)
			if spells[0].([]any)[0] != int64(1) || spells[len(spells)-1].([]any)[0] != int64(2001) {
				t.Fatal("usefulness or stable tie selection lost")
			}
			again, err := (Auras{}).Write(n, []model.Fight{f})
			if err != nil || !reflect.DeepEqual(out, again) {
				t.Fatal("clipping nondeterministic", err)
			}
		})
	}
}

func TestAurasClippingKeepsLongestIntervals(t *testing.T) {
	n, f := auraBudgetFight([]int{1}, nil, 1001)
	f.Events[len(f.Events)-1].TimeMs = f.StartMs + 2020
	out, err := (Auras{}).Write(n, []model.Fight{f})
	if err != nil {
		t.Fatal(err)
	}
	v := out[0].Value
	row := v["players"].([]any)[0].(object)["auras"].([]any)[0].(object)
	pairs := row["intervals"].([]any)
	if v["truncated"] != true || len(pairs) != 2000 || pairs[0] != int64(0) || pairs[len(pairs)-2] != int64(2000) || pairs[len(pairs)-1] != int64(2020) || row["uptimeMs"] != int64(1020) {
		t.Fatal("interval selection or observed uptime lost", row)
	}
}

func TestAurasClippingByteBoundaries(t *testing.T) {
	n, f := auraBudgetFight([]int{10}, nil, 2)
	out, err := (Auras{}).Write(n, []model.Fight{f})
	if err != nil {
		t.Fatal(err)
	}
	part, _, err := makePart(document{}, "", out[0].Value)
	if err != nil {
		t.Fatal(err)
	}
	for _, compressed := range []bool{false, true} {
		for _, over := range []bool{false, true} {
			fresh, err := (Auras{}).Write(n, []model.Fight{f})
			if err != nil {
				t.Fatal(err)
			}
			rawCap, gzipCap := len(part.JSON), len(part.Gzip)
			if over {
				if compressed {
					gzipCap--
				} else {
					rawCap--
				}
			}
			if err := fitAuraBytes(fresh[0].Value, rawCap, gzipCap); err != nil {
				t.Fatal(err)
			}
			got, _, err := makePart(document{}, "", fresh[0].Value)
			if err != nil || len(got.JSON) > rawCap || len(got.Gzip) > gzipCap || (fresh[0].Value["truncated"] == true) != over {
				t.Fatal("byte boundary not clipped", err)
			}
			if !over && !bytes.Equal(got.JSON, part.JSON) {
				t.Fatal("at cap changed")
			}
		}
	}
	if err := fitAuraBytes(out[0].Value, 1, 1); err == nil {
		t.Fatal("impossible minimum accepted")
	}
}

func TestAurasClippedSiteContract(t *testing.T) {
	root := os.Getenv("BROWSE_SITE_ROOT")
	if root == "" {
		t.Skip("live clipped aura reader/render check needs BROWSE_SITE_ROOT")
	}
	payloads := []any{}
	counts := make([]int, 40)
	for i := range counts {
		counts[i] = 200
	}
	counts[39]++
	many := make([]int, 41)
	for i := range many {
		many[i] = 1
	}
	for _, tc := range []struct {
		players, enemies []int
		spans            int
		truncated        bool
	}{
		{counts, nil, 0, true}, {many, nil, 1, true}, {[]int{2001}, nil, 1, true},
		{[]int{1}, nil, 61, false}, {[]int{0}, []int{41}, 1, false},
		{[]int{1}, nil, 1000, false}, {[]int{1}, nil, 1001, true},
		{[]int{0}, []int{2000}, 1, false}, {[]int{0}, []int{2001}, 1, true},
		{[]int{200, 100}, []int{40, 40, 21}, 50, true},
	} {
		n, f := auraBudgetFight(tc.players, tc.enemies, tc.spans)
		out, err := (Auras{}).Write(n, []model.Fight{f})
		if err != nil {
			t.Fatal(err)
		}
		if (out[0].Value["truncated"] == true) != tc.truncated {
			t.Fatal("unexpected fixture truncation")
		}
		payloads = append(payloads, out[0].Value)
	}
	// A real spell-table drop changes exactly its configured cell, not its peers.
	{
		n, f := auraBudgetFight([]int{0}, []int{2001}, 1)
		w, err := NewAuras(AuraConfig{Consumables: []AuraSpell{{SpellID: 9999, Name: "Synthetic flask", Category: "flask", Evidence: "Synthetic", Ticked: true}}})
		if err != nil {
			t.Fatal(err)
		}
		out, err := w.Write(n, []model.Fight{f})
		if err != nil {
			t.Fatal(err)
		}
		payloads = append(payloads, out[0].Value)
	}
	config := AuraConfig{}
	for i := 0; i < 2001; i++ {
		config.RaidBuffs = append(config.RaidBuffs, AuraSpell{SpellID: int64(100000 + i), Name: "Synthetic buff", Category: "class", Evidence: "Synthetic", Ticked: true})
	}
	writer, err := NewAuras(config)
	if err != nil {
		t.Fatal(err)
	}
	n, f := auraBudgetFight(many, nil, 1)
	out, err := writer.Write(n, []model.Fight{f})
	if err != nil {
		t.Fatal(err)
	}
	payloads = append(payloads, out[0].Value)
	out, err = (Auras{}).Write(n, []model.Fight{f})
	if err != nil {
		t.Fatal(err)
	}
	if err := fitAuraBytes(out[0].Value, 1024, 1024); err != nil {
		t.Fatal(err)
	}
	payloads = append(payloads, out[0].Value)
	raw, err := json.Marshal(payloads)
	if err != nil {
		t.Fatal(err)
	}
	script := `import {readFileSync} from 'node:fs'; import {pathToFileURL} from 'node:url'; import {createRequire} from 'node:module';
 const root=process.argv[1], require=createRequire(root+'/package.json');
 const {createElement}=require('react'),{renderToStaticMarkup}=require('react-dom/server');
 const {AurasSchema,AurasContent}=await import(pathToFileURL(root+'/src/lib/companion/extras/auras.ts'));
 const values=JSON.parse(readFileSync(0,'utf8'));
 for(const raw of values){const value=AurasSchema.parse(raw);const night={players:Array.from({length:41},(_,i)=>({name:'Synthetic player '+i}))};
 const html=renderToStaticMarkup(createElement(AurasContent,{value,night}));
 if(html.includes('Some auras not shown')!==!!value.truncated||html.includes('data-aura-interval'))throw Error('clipped note/lazy contract');
 const dropped=value.consumables.filter(c=>c.droppedSpellId!==undefined).length;
 const unconfigured=value.consumables.filter(c=>c.spell===null&&c.droppedSpellId===undefined).length;
 if((html.match(/\? unavailable/g)||[]).length!==dropped||(html.match(/\? not configured/g)||[]).length!==unconfigured)throw Error('cell labels');}
 console.log('real reader, truncation note and cell labels verified for '+values.length+' Go payloads');`
	cmd := exec.Command("node", "--disable-warning=MODULE_TYPELESS_PACKAGE_JSON", "--input-type=module", "-e", script, filepath.Clean(root))
	cmd.Stdin = bytes.NewReader(raw)
	text, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("site clipped contract: %v\n%s", err, text)
	}
	t.Log(string(text))
}
