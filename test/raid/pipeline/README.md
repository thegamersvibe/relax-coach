# Pipeline module

`tools/raidtest.py` auto-discovers this module's `module.json`. It registers the
raid pipeline package (`desktop/internal/raid/pipeline/`: page assembly, the
night table and EXPLAIN) as a mutation boundary, so behaviour mutants in it run
against the package's own tests.

- `python3 -I -B tools/raidtest.py pipeline`: the package tests under `-race`.
- `python3 -I -B tools/raidtest.py --mutants pipeline`: compile-valid mutants
  of EXPLAIN's reading of the score (the counted fights, the wipes line and its
  weights), each checked against its named passing test through Go overlays.

EXPLAIN never selects or weighs fights itself: the counted fights and their
weights come from `score.NightContributing`, which reads the night's own
contributing-fight set (`score` module). The mutants here pin that EXPLAIN
reads that set with the run kind the night was scored with, counts only those
fights and shows the weights it was given.
