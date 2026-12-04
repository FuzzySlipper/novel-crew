# novel-crew

A pipeline for building long genre fiction like a game project. The book is
solved completely before any prose is written: world, characters, plot and
every scene. Cheap models then run a prose writer through that build
repeatedly, to find where it is thin and to calibrate it. A state-of-the-art
model writes the final pass. Coordination between the models goes through the
crew messaging fabric and crew-board.

Status: `novelist new`, `lint`, `state`, `compile`, `run`, `write`, `check`,
`report`, `notes`, `questions`, `stop` and `serve` are built over a
den-wiki-format canon. A book can start with an interview
(`novelist new … --interview`) that a person answers on the pages.
Agents do the work through the command, setting `NOVELIST_ACTOR` to who they
are; `novelist serve` shows it live on the LAN: where each scene stands,
who is working, what happened, notes people leave for the agents, and
questions the agents ask them. The design is [`docs/spec.md`](docs/spec.md); a small
fixture canon for the tests is in `testdata/salt-ledger`.
