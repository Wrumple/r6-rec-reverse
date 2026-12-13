# r6-rec-reverse

**What is inside a Rainbow Six Siege replay file (`.rec`), and how to read it.**

When you save a match replay, the game writes one `.rec` file per round. Ubisoft
does not document that format. This project works it out, and shares what it finds.

It is not a replay viewer and it does not compute statistics. It is the
groundwork that such tools can build on (for example
[wnc-replay/replay-tool](https://github.com/wnc-replay/replay-tool)).

## Where we are

- We can split **the whole file** into its parts. No zone is unreadable any more.
- We know for sure what about **19 %** of the data means, and we have a good idea
  for another **24 %**.
- For the remaining **56 %**, we know how it is cut up, but not yet what it is for.

Measured on 79 rounds of Y11S1. On 144 rounds of Y11S3, the same figures are 20 %,
26 % and 55 %. The detailed numbers are in [docs/STATUS.md](docs/STATUS.md).

## What you can get from a replay

### Confirmed

Re-tested on many rounds.

| Information | Details |
|---|---|
| Match | map, mode, date, game version, round number, score, team names |
| Players | name, team, operator, and which character on the map is theirs |
| Operator bans | for both teams |
| Round timer | preparation, action and end of round |
| Positions | where players, drones and objects are, and which way they face |
| Aim | where each player is looking |
| Feet | position of the feet and toes |
| Health | alive, overhealed, wounded, down, dead, and the moment of death |
| Kill feed | killer, victim, teams, headshot |
| Scoreboard | score, kills, assists, deaths |
| Objects | when and where something appears on the map |
| Spectating | which player someone is watching |
| Exact time | the second at which each thing happens |
| Defuser planted | who plants, when it starts and when it is finished (checked on Y11S3) |
| Item in hand | which gadget, ability or drone a player is handling (Y11S3 only; Y11S4 under Probable) |
| Reloading | when a player reloads (Y11S3 only; Y11S4 under Probable) |
| Throws | when a gadget is thrown or a drone launched (Y11S3 only; Y11S4 under Probable) |
| On a drone or camera | when a player looks through one; some cases are missed (Y11S3 only; Y11S4 under Probable) |

### Probable

It reads well and the values make sense, but the meaning still has to be
validated independently.

| Information | Details |
|---|---|
| Revives | who revives whom, and when (16 cases seen so far, all consistent) |
| Actions in Y11S4 | item in hand and its name, throws, deploys, abilities, reloads, drone or camera view (11 rounds, 3 matches, one recorder) |
| Posture | standing, crouched, prone, on a rope, down |
| Movement | speed, direction, walking or sprinting, leaning, aiming down sights |
| Shots | where they start, their direction and their range |
| Ammo | ammo left, reloads |
| Reload type | empty magazine, rounds left, shell by shell (Y11S3 and Y11S4) |
| Rappel | on the rope, moving or still, and since when (Y11S3 and Y11S4) |
| Weapon in hand | putting away, drawing, shots, class and fire mode (Y11S3 and Y11S4) |
| Equipment | weapon attachments and skins |
| Gadgets | which gadget and where (30 types seen so far) |
| Reinforcements and barricades | where they are placed |
| Destruction | holes in walls |
| Pings | position and type |
| Bullet impacts | position and surface |
| Sounds | start, position and category |
| Visual effects | when, and often where |
| Defuser disabled | who disables it, and when |
| Hits & damage | incoming hit side (front/back/left/right/blast), weapon damage class, and hit region (head, torso, pelvis, arms, legs) |
| Reinforcing | when a player is reinforcing a wall or hatch (`IsReinforcing`) |

### Not yet

- Most of what is stored about players besides the list above (weapon block fields are mapped on Y11S4, but several D-group fields remain framed-only).
- What most operator abilities do, in detail (a first set of operator-specific words in the player block has been isolated on Y11S4).
- Exact bone-level hit zones beyond head vs torso vs arms/legs.

### Which seasons?

| Season | State |
|---|---|
| Y11S1 | measured here, on 79 rounds |
| Y11S3 | measured here, on 191 rounds recorded by a spectator |
| Y11S4 | reported by a contributor on 49 rounds from 7 matches, not re-checked by the maintainer |
| Y8S1 to Y11S3 | reported by a contributor on 38 rounds, not re-checked by the maintainer |

## Good to know

- The `recexport` command writes the main information to files, see
  [Export your replays](#export-your-replays). The rest is read by separate Go
  functions, or described in the documentation.
- What a player is doing (item, reload, rope, revive…) is read by
  `format.DecodeY11S3PlayerActions` (Y11S3) and `format.DecodeY11S4PlayerActions`
  (Y11S4, probable). `recexport` exports item, reload, swap, rappel, observation,
  and pickup actions in `actions.csv`.
- Player positions and aim are read by `format.PlayerSamples`. Full trajectories
  of players and drones (position, orientation, aim, posture, death, last hit)
  are read by `format.PlayerMovement` and `format.EntityMovement`.
- The names of weapons and gadgets come from contributed tables that have not
  been checked independently yet (spot-checked on 11 Y11S4 rounds: 47/47
  operators and 35/35 timeline weapons).

## Export your replays

`recexport` reads a folder of `.rec` files and writes files you can open in a
spreadsheet or load in a script. You need [Go](https://go.dev/dl/) 1.23 or later.

```bash
go run ./cmd/recexport my-replays/ -o result/
```

The output folder must be empty or not exist yet. There is one folder per match
and per round, for example `result/match-01/round-01/`. Rounds are grouped with
the original file names (`Match-…-R01.rec`, or `<match uuid>-0.rec`) and their
folder. Files with another name are grouped with the match id stored in the file,
which is never written. Keep the rounds of a match in the same folder.

| Option | Meaning |
|---|---|
| `-o` | output folder |
| `-jobs` | parallel worker count (default: number of CPUs) |
| `-with-identity` | also write `identity.json` in each round folder. Off by default, see [Privacy](#privacy) |
| `-hz` | maximum position rows per second and per player, 10 by default; `0` keeps every update |

**`match.json`**: written once per match folder (`match-01/match.json`) with the
map, mode, exported rounds, score progression, deduplicated operator bans, and
anonymous per-player match stats (`P1`…: rounds played, operators, K/D/A,
headshots, opening kills/deaths, downs, revives, plants, defuses).

**`round.json`**: season, game version and build, map, mode, match type, playlist,
game settings, round number, planned rounds and overtime, score before and after
the round, winning team, phases with their duration, operator bans, recording
duration and round summary (`kills`, `headshots`, `suicides`, `teamkills`,
`downs`, `revives`, defuser flags, `opening_kill`), `confidence` of
each field and column, and `warnings`. Read the warnings: they say what is missing.
`map_id`, `mode_id`, `playlist_category`, `settings` and `match_result` are raw values
of the game; `null` means not in the file. We do not know what `match_result` means.

**`players.csv`**

| Column | Content |
|---|---|
| `player` | `P1` to `P10`, the same player during the whole match (`P11` and more for substitutes). It starts again at `P1` in each match |
| `team` | `0` or `1` |
| `side` | `attack` or `defense` |
| `operator` | operator name |
| `portrait_id` | id of the operator portrait |
| `primary_weapon_id`, `secondary_weapon_id`, `primary_gadget_id`, `secondary_gadget_id` | loadout, as ids of the game. We have no checked names for them. These ids are not the same as `weapon_id`. The primary gadget is the operator's own ability, the secondary one is a choice. Sentry and Striker have no ability: they choose two different secondary gadgets |

**`positions.csv`**

| Column | Content |
|---|---|
| `t` | seconds since the start of the recording |
| `player` | `P1`… |
| `x`, `y`, `z` | position in metres, `z` is up |
| `yaw` | where the player looks, in degrees: 0 = +x, 90 = +y |
| `pitch` | in degrees, positive = up |

A row is written only when the game writes something new for this player. No
row means no change. The last position and the last aim known are repeated.

**`events.csv`**

| Column | Content |
|---|---|
| `t` | seconds since the start of the recording |
| `type` | `kill`, `dbno` (down), `revive`, `death`, `phase` or `defuser` |
| `player` | who does it: the killer, the player who downed someone (`dbno`), the player who revives a teammate (`revive`), the planter (`defuser`). For `death`, the player who dies. Empty if unknown |
| `target` | the victim of a `kill` or `dbno`; the player who gets up for a `revive`; `prep`, `action` or `end` for a `phase`; `plant_started`, `planted`, `disabled` (the defense won) or `stopped` (winner unknown) for `defuser` |
| `weapon` | for a `kill`, empty if the weapon is unknown |
| `weapon_id` | id of the weapon of a `kill`, also when it has no name |
| `headshot` | `true` or `false`, for a `kill` |
| `confidence` | `confirmed` or `probable` |

`confirmed` means that the [registry](data/HYPOTHESES.md) validates it **and** the
replay is from Y11S1. Everything else is `probable`. In `events.csv` it is about
the type, the players and the headshot. `t` and `weapon` are always `probable`. A
kill is `confirmed` when the kill feed shows the same killer, victim and headshot.

**Other files**

| File | Content |
|---|---|
| `health.csv` | `t`, `player`, `health`, `max_health`, `state` (`alive`, `overheal`, `wounded`, `dbno`, `dead`). From the start of the action phase, one row per change. `overheal` was seen with Finka and with Thunderbird's Kona Station. Rook's armour adds 25 to `max_health` |
| `timer.csv` | `t` and the timer shown on screen, in seconds |
| `spectating.csv` | who a dead player watches: `t`, `player`, `target` (empty = nobody) |
| `objects.csv` | `t` and `t_end` (empty = still there), `object` (`O1`…), `type_id`, `kind` (see below), `name`, `owner` (player it belongs to, the last one if it changed), `width` of a barricade in metres |
| `sounds.csv` | `t`, `t_end` (empty = no end in the file), `sound_id` (empty if unknown), `category`, `player` who makes it, `x`, `y`, `z` |
| `object_states.csv` | `t`, `object`, `state`, `placed`, `x`, `y`, `z`, `yaw`. `state`: `world`, `attached` (carried or stuck to something), `reserve` (not in play) or `broken` (barricade removed). `placed`: `true` when the object is put down or active. `yaw` is the direction of the width of a wall or barricade |
| `owners.csv` | `t`, `object`, `player`: one row for the first owner seen and one per change (capture) |
| `shots.csv` | `t`, `player`, `weapon_object`, start `x`, `y`, `z` and end `end_x`, `end_y`, `end_z` of the line of fire |
| `holes.csv` | `t`, `x`, `y`, `z`, direction `dir_x`, `dir_y`, `dir_z`, `on` (`map`, `barricade` or `reinforcement`), `object`, `source_id` of what made the hole, `panel` hit (`MAP1`…, only for `map`) |
| `panels.csv` | fixed parts of the map that have a hole or a state: `panel`, centre `x`, `y`, `z`, and `normal_x`, `normal_y`, `normal_z`, the direction through the wall. Two panels hit by the same blast, back to back, make a hole through the wall |
| `map_states.csv` | `t`, `x`, `y`, `z`, `yaw`, `state`, `panel`: raw state of fixed parts of the map such as hatches (`32768` = intact) |
| `impacts.csv` | bullet and blast marks: `t`, `x`, `y`, `z`, `player_hit` |
| `effects.csv` | `t`, `t_end`, `effect` (`E1`…), `effect_id`, `kind` (`frag`, `stun`, `impact`, `smoke`, `fire`, `gas`, `swarm`, `laser` or empty), `x`, `y`, `z` |
| `effect_points.csv` | points of a cloud (gas, fire, swarm): `t`, `effect`, `x`, `y`, `z` |
| `pings.csv` | `t`, `player`, `kind` (`yellow`, `red` or `smart`), `x`, `y`, `z` |
| `posture.csv` | `t`, `player`, `stance`, `lean` (`-1`, `0`, `1`), `ads` (aims down sights), `gait`, `movement`. One row per change |
| `actions.csv` | Y11S3 and Y11S4 (Y11S4 probable): `t`, `player`, `action` (`throw`, `deploy`, `drone`, `ability`, `none`), `phase` (`take_out`, `hold`, `release`, `placing`, `put_away`, or the game's number), `item_id`, `item` (gadget or ability name, empty if not named yet), `reload_phase`, `swap_phase`, `rappel_phase`, `observation_phase`, `pickup_id`, `pickup`. One row per change |
| `watching.csv` | camera or drone a living player looks at: `t`, `player`, `object`, or `x`, `y`, `z` for a camera of the map. All empty = back to the character |
| `inventory.csv` | `t`, `player`, `slot`, `count` (rounds in the weapon, or gadgets left), `reserve`, `max` |
| `reloads.csv` | `t`, `t_end`, `player`, `slot` |
| `equipped.csv` | `t`, `player`, `slot` (`primary_weapon`, `secondary_weapon`, `gadget_launcher`, or empty for anything else), `slot_code` of the game |

An object in `objects.csv` exists in the game, but it is not always visible or used:
the game creates many of them in advance. Objects that are part of the map are left
out. The sounds are ids, not names.

`kind` of an object: `defuser`, `reinforcement`, `barricade`, `drone` (anything a player
drives), `camera` (can be watched), `character` (Iana's hologram, Skopós's second body),
`loot` (what Solid Snake can pick up from an eliminated player), `phone` (ringing phone of Dokkaebi's call),
`thrown` (thrown or launched: grenades, and gadgets that fly before they stick), `gadget`
(placed), `weapon` (in hand), `dropped_weapon`, `held_item`, or empty when unknown. Some
gadgets are two objects: the one that is thrown and the one that opens.

`owner` comes from the player account in the updates of the object. It is empty for the
defuser, which changes hands, for dropped weapons and for objects the game never links to
a player. A drone captured by Mozzie belongs to Mozzie, and a gadget taken by Brava belongs
to Brava. `owners.csv` has the first owner and the time of the change. Most names are empty, because the public catalogs do not have them.

The tables from `object_states.csv` down are `probable`. They start from what the game
file says, but three things are deduced: the `player` of a shot is the nearest living
player to its start (less than 2.5 m, otherwise empty), the `kind` of an effect comes
from the events seen at the same time, and `broken` comes from the shape of the update.
The game writes traces while a weapon fires, not one per bullet: we keep one per weapon
every 0.1 s, so do not count bullets with `shots.csv`, use `inventory.csv`. `-hz` also
limits the rows of a moving object. Original damage of the map (first second) is left
out of `holes.csv` and `impacts.csv`. An object that was created attached to another
one has no row in `object_states.csv`, because its position is relative.

### Rebuild a round from these files

Everything is in metres and seconds, with `z` up, so you can draw a round from scratch.

1. Read `round.json` for the map, the phases and the winner, and read its `warnings`.
2. Read `players.csv` for the team, side and operator of each `P1`…`P10`.
3. For each player, take the rows of `positions.csv` in order of `t`. Between two rows,
   keep the last position: no row means the player did not move. Stop at the `death`.
4. Draw `events.csv` (kills, downs, revives, defuser) and `health.csv` at their `t`.
5. Add the objects: `objects.csv` says what they are, `object_states.csv` where they are.
   Link them with `object`.
6. Add what you need: `shots.csv`, `holes.csv` and `panels.csv`, `effects.csv`,
   `pings.csv`, `sounds.csv`, `inventory.csv`, `watching.csv`.

You must bring the map: the files have no floor plan, no walls, no room names and no
floors, only the name of the map and positions. Line up your own plan with a few known
positions. The bomb site is not in the files either: you can only deduce it when the
defuser is planted.

### Report a bug

The data can be wrong in places: please tell us, so it can be fixed.
[Open an issue](https://github.com/SorrowXXX/r6-rec-reverse/issues/new) for example for:

- a wrong or missing name (weapon, gadget, operator, map);
- a wrong distance, position or direction;
- an event, an object or an owner that is missing, or at the wrong time;
- a file that is skipped or a command that fails.

Please give the season and the map (`round.json`), the file and the line, and what you
saw in the game at that time. If you know the right name of an id, tell us too.
**Do not post a `.rec` file, `identity.json` or a player name.** Write `P3`, not the name.

### Privacy

By default, the files contain no player name, account id, team name, date or source
file name. With `-with-identity`, each round folder also gets `identity.json`: the
name, account id and profile id of `P1`…, the team names, the date, the match id and
who recorded the replay. The other files do not change. This is personal data of
every player: keep it for yourself, and delete these files before you share.

The terminal does show file names, which contain the date, so be careful when you
share a screenshot. Someone who was in the match can still recognise it from the
map, the score and the operators.

### Limits

- The export was checked the most on Y11S1 (79 rounds). For another season you get a
  warning, and data can be missing. Old files without a time table are skipped.
- Y11S3 was tested on 38 competition rounds (6 matches, 6 maps) and on 47 rounds of
  custom games (some are the same): all the files give 10 players with positions. It
  stays `probable`, because `confirmed` is kept for Y11S1. Ranked Y11S3 matches were
  not tested.
- Quick test on 3 rounds each: Y10S4 gives kills, deaths, bans and positions. Y10S1
  gives kills and deaths, but no positions and no bans.
- Y11S4 was only tested with synthetic data.
- A file that cannot be read is skipped with a message, and the others continue.
- Who downed a player, who revives, who plants the defuser and `plant_started` exist from Y11S3
  only. Y11S1 files do not have them in the part we read.
- A `revive` is a player who was down and is alive again. It is always `probable`.
  We found 7 in 79 Y11S1 rounds and 3 in 79 Y11S3 rounds. The 3 Y11S3 ones are also
  in the game's own event list, and the reviver stands less than 1 m away. Finka's
  ability also gives a `revive`, from a distance: seen once in Y11S1, the player got
  up with 30 health instead of 20.
- A `plant_started` without `planted` is a plant that was not finished.
- Which team made a ban is not exported.
- A kill and the matching death are two separate events. Their times can differ by
  some hundredths of a second.
- A player who kills themself appears as `player` and `target` of the same `kill`.
- A player who leaves can get a `death` without a `kill`. It is marked `probable`.
- Sometimes a player is missing from the file header. Their team, side and
  operator are then empty.
- Map names are the names of `format/catalogs.go`, for example `BorderY10`.
- Not exported: the names of the loadout items and sounds, and the shape of holes.
- 79 rounds give about 119 MB of files, half of it in `sounds.csv`.

## How to help

You do not need to know reverse engineering:

- **Record a test replay.** In a custom game, do one simple action at a precise
  time (crouch, reload, throw a drone…). That is the fastest way to understand
  what is left. The list is in
  [docs/CONTROLLED_REPLAYS.md](docs/CONTROLLED_REPLAYS.md).
- **Have replays from another season?** Open an issue.
- **Found a mistake?** [Report it](#report-a-bug).

**Never post a `.rec` file publicly.** It contains the names of every player in
the match. Share it only with their agreement.

---

# For developers

| File | Content |
|---|---|
| [docs/STATUS.md](docs/STATUS.md) | coverage numbers and known issues |
| [docs/FORMAT.md](docs/FORMAT.md) | the format specification |
| [data/HYPOTHESES.md](data/HYPOTHESES.md) | every hypothesis, its evidence and its status |
| [data/hashes.csv](data/hashes.csv) | named hashes |

## Layout

```
rec/                 open a .rec: V7/V8 container, frame time table, zstd decompression
                     (header and fallback adapted from r6-dissect, MIT)
format/              exact parsers: prelude + channels, HUDChannel operations & operator bans,
                     ControllerChannel player table (Y11S1, Y11S3, Y11S4), player life timeline,
                     EntityChannel player/drone movement, posture and last hit,
                     TimelineChannel typed events, WorldChannel round phases,
                     player positions and aim
internal/rectest/    synthetic data for the tests only
cmd/coverage/        byte-level coverage of one or many replays (-jobs, -diff, -fail-on-regress)
cmd/recexport/       export replays to match.json, round.json and CSVs (-jobs), without player names
cmd/recdump/         inspect a replay's layout, channels (-channel, -tick, -hash, -json), or dump stream
cmd/recvalidate/     cross-channel consistency and corpus integrity checker (-jobs, -json)
docs/STATUS.md       coverage numbers and known issues
docs/FORMAT.md       the format specification
docs/CONTROLLED_REPLAYS.md   custom-game protocols that would settle the remaining fields
data/HYPOTHESES.md   every hypothesis tested so far, with its evidence and status
data/hashes.csv      named hashes (hash, name, value, context, status)
```

## Usage

Requires Go 1.23+.

```bash
go run ./cmd/recdump -o round.bin path/to/Match-…-R01.rec
go run ./cmd/recdump -channel timeline -tick 100:500 -json path/to/Match-…-R01.rec
go run ./cmd/recdump -hash 0xC9762625
go run ./cmd/coverage -top 30 path/to/replay-folder
go run ./cmd/coverage -diff base.json -fail-on-regress path/to/replay-folder
go run ./cmd/recvalidate -json path/to/replay-folder
go run ./cmd/recexport -o result path/to/replay-folder
```

`coverage` walks folders recursively, aggregates the results, and prints the
channels, the record types and property hashes that are still not understood,
and the largest framed-only runs. `-json report.json` writes the full report;
`-shuffle` runs the anti-chance control (a grammar must not accept shuffled data).

## How the work is done

Each pass follows the same loop: measure coverage, propose hypotheses, have a
separate validator re-test each one with its own scripts on at least 20 rounds
from at least 3 matches, integrate only what is validated, then measure again.
The passes so far were run with a team of AI agents (Claude Code) directed by
the maintainer. The registry in `data/HYPOTHESES.md` records what was validated,
what is only probable and what was rejected.

## Contributing

- Pick a framed area from the coverage report or a `probable` row in
  `data/HYPOTHESES.md`, and bring evidence that holds on many rounds.
- Name hashes: `crc32("SomeFieldName")` with Python's `zlib.crc32`; see
  `data/hashes.csv` for the `uncertain` ones to confirm.
- Record a controlled replay from `docs/CONTROLLED_REPLAYS.md`.
- Replays from other seasons are welcome: results so far cover Y11S1, Y11S3 and Y11S4.

Do not commit `.rec` files.

## Credits

- [r6-dissect](https://github.com/redraskal/r6-dissect) by redraskal (MIT) for
  the original header and decompression logic, see `rec/LICENSE-r6-dissect`.
- [wnc-replay/replay-tool](https://github.com/wnc-replay/replay-tool) and its
  contributors for the first version of the format reference.

Independent fan project, not affiliated with or endorsed by Ubisoft. Rainbow Six
Siege is a trademark of Ubisoft.

## License

MIT, see `LICENSE`.
