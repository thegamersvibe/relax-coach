package main

import "time"

// hostedTestBudget is the wall-clock budget a hosted refresh test gives a
// fetch whose expected outcome is not a timeout. The test sites answer at once,
// so the budget only has to outlast scheduling delay on a loaded -race run: 30 s
// is 30x the 1 s that such a run spent (REL1917F) and still far inside the
// 20 min test timeout. It is not hostedBaselineTimeout, so production tuning
// does not move the tests. Deliberate timeout tests keep their own short limit
// against a site that hangs until the client gives up.
const hostedTestBudget = 30 * time.Second
