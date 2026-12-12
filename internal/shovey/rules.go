// Island evidence rules ported from git.waozi.xyz/waozi/shovey at 21e2305b2a63.
package shovey

type ShoveyGame struct {
	Tiles       [240]int32
	Decorations [240]int32
	Ground      [240]int32
	Objects     [240]int32
	LightFrom   [240]int32
	Level       int32
	Player      int32
	Direction   int32
	Powers      int32
	Keys        int32
	Moves       int32
	Teleports   int32
	FinaleLevel int32
	Won         bool
	Lost        bool
}

type ShoveyTally struct {
	Balls  int32
	Apples int32
	Closed int32
}

const Width = 12
const Height = 20
const Cells = 240
const Trail = 1
const Reverse = 2
const Charged = 4
const Ammo = 8
const Slide = 16
const CrackedWall = 62
const Pit = 65
const Ice = 70
const CrackedFloor = 71
const Bomb = 72
const Duck = 82
const Chicken = 82
const Dog = 82
const Turtle = 83
const Tree = 84
const Crab = 88
const Fish = 89
const Gate = 92
const Lever = 93
const LeverOn = 94
const Door = 104
const DoorOpen = 105
const Lantern = 106
const Boulder = 122
const OpenGate = 123
const MossWall = 127
const MossButton = 131
const LastButton = 134
const BlueGoal = 143
const GreenGoal = 147
const Boat = 148
const FloatingCrate = 149
const MirrorNe = 150
const MirrorNw = 151
const LaserLeft = 152
const LaserUp = 153
const LaserRight = 154
const LaserDown = 155
const LaserReceiver = 156
const Bees = 167
const Hive = 168
const ShooterLeft = 169
const ShooterUp = 170
const ShooterRight = 171
const ShooterDown = 172
const LastKind = 172
const ShooterInterval = 3
const Mushrooms = 135
const LilyPads = 138
const Bush = 139
const Barrel = 141
const Stump = 142
const Pine = 158
const MossyBoulder = 160
const Fern = 161
const ForestFloor = 162
const CaveFloor = 163
const CaveWall = 164
const Crystals = 165
const Lava = 166
const EventNone = 0
const EventPush = 1
const EventPit = 2
const EventGoal = 3
const EventPickup = 4
const EventDoor = 5
const EventTeleport = 6
const EventShot = 7
const EventWon = 8
const EventLost = 9
const RulesActions = 60000
const RulesTraceBytes = 240000

var shoveyEnter int32 = -1

func neighbor(position int32, direction int32) int32 {
	if position < 0 || position >= 240 {
		return -1
	}
	if direction == 0 && position%12 > 0 {
		return position - 1
	}
	if direction == 1 && position >= 12 {
		return position - 12
	}
	if direction == 2 && position%12 < 11 {
		return position + 1
	}
	if direction == 3 && position < 228 {
		return position + 12
	}
	return -1
}

func ballColor(kind int32) int32 {
	if kind >= 1 && kind <= 3 {
		return kind
	}
	if kind >= 44 && kind <= 46 {
		return kind - 40
	}
	return -1
}

func pitColor(kind int32) int32 {
	if kind >= 4 && kind <= 6 {
		return kind - 3
	}
	if kind >= 47 && kind <= 49 {
		return kind - 43
	}
	return -1
}

func paintColor(kind int32) int32 {
	if kind >= 15 && kind <= 17 {
		return kind - 14
	}
	if kind >= 50 && kind <= 52 {
		return kind - 46
	}
	return -1
}

func ballForColor(color int32) int32 {
	if color >= 1 && color <= 3 {
		return color
	}
	if color >= 4 && color <= 6 {
		return color + 40
	}
	return -1
}

func colorBlock(kind int32) bool {
	return (kind >= 36 && kind <= 38) || (kind >= 53 && kind <= 55)
}

func colorRest(kind int32) bool {
	return kind == 36 || kind == 53
}

func goalBlock(kind int32) int32 {
	if kind == 39 {
		return 36
	}
	if kind == 143 {
		return 37
	}
	if kind == 144 {
		return 38
	}
	if kind == 145 {
		return 53
	}
	if kind == 146 {
		return 54
	}
	if kind == 147 {
		return 55
	}
	return -1
}

func colorGoal(kind int32) bool {
	return goalBlock(kind) >= 0
}

func goalDone(ground int32, object int32) bool {
	if ground == 39 {
		return colorRest(object)
	}
	return object == goalBlock(ground)
}

func cellKind(kind int32) bool {
	return kind >= 0 && kind <= 134 || colorGoal(kind) || kind == 148 || kind == 141 || kind == 149 || isMirror(kind) || laserEmitter(kind) || kind == 156 || kind == 167 || kind == 168 || shooter(kind)
}

func home(kind int32) bool {
	return kind == 7 || kind == 148
}

func materialFloor(kind int32) bool {
	return kind >= 99 && kind <= 103
}

func decorFloor(kind int32) bool {
	return kind >= 57 && kind <= 61 || materialFloor(kind)
}

func blockingDecoration(kind int32) bool {
	return kind == 84 || kind == 106 || kind == 122 || (kind >= 139 && kind <= 142 && kind != 141) || (kind >= 158 && kind <= 160) || kind == 165
}

func solidDecor(kind int32) bool {
	return (kind >= 62 && kind <= 64) || kind == 76 || blockingDecoration(kind) || (kind >= 95 && kind <= 98) || kind == 164
}

func isMirror(kind int32) bool {
	return kind == 150 || kind == 151
}

func laserEmitter(kind int32) bool {
	return kind >= 152 && kind <= 155
}

func shooter(kind int32) bool {
	return kind >= 169 && kind <= 172
}

func drop(kind int32) bool {
	return kind == 65 || kind == 166
}

func mossColor(kind int32) int32 {
	if kind == 14 {
		return 0
	}
	if kind >= 127 && kind < 131 {
		return (kind - 127) + 1
	}
	return -1
}

func buttonColor(kind int32) int32 {
	if kind == 13 {
		return 0
	}
	if kind >= 131 && kind <= 134 {
		return (kind - 131) + 1
	}
	return -1
}

func gateStartsOpen(kind int32) bool {
	return kind >= 123 && kind <= 126
}

func gateColor(kind int32) int32 {
	if kind == 92 {
		return 0
	}
	if gateStartsOpen(kind) {
		return kind - 123
	}
	if kind >= 107 && kind <= 113 && (kind-107)%3 == 0 {
		return 1 + ((kind - 107) / 3)
	}
	return -1
}

func leverColor(kind int32) int32 {
	if kind == 93 || kind == 94 {
		return 0
	}
	if kind >= 108 && kind <= 115 && (kind-108)%3 < 2 {
		return 1 + ((kind - 108) / 3)
	}
	return -1
}

func lever(kind int32) bool {
	return leverColor(kind) >= 0
}

func leverActive(kind int32) bool {
	return kind == 94 || (kind >= 108 && kind <= 115 && (kind-108)%3 == 1)
}

func closedDoor(kind int32) bool {
	return kind == 104 || (kind >= 116 && kind <= 120 && kind%2 == 0)
}

func openDoor(kind int32) bool {
	return kind == 105 || (kind >= 117 && kind <= 121 && kind%2 == 1)
}

func fish(kind int32) bool {
	return kind >= 89 && kind <= 91
}

func animal(kind int32) bool {
	return kind == 82 || kind == 83 || kind == 88 || fish(kind)
}

func arrow(kind int32) int32 {
	if kind >= 66 && kind <= 69 {
		return kind - 66
	}
	return -1
}

func colorPortal(kind int32) bool {
	return (kind >= 73 && kind <= 75) || (kind >= 85 && kind <= 87)
}

func crate(kind int32) bool {
	return kind == 9 || kind == 141
}

func shoveyRulesShoveyMovable(kind int32) bool {
	return ballColor(kind) > 0 || crate(kind) || kind == 19 || kind == 28 || colorBlock(kind) || kind == 40 || kind == 72 || isMirror(kind) || kind == 168
}

func hasIce(game *ShoveyGame) bool {
	for at := int32(0); at <= 239; at++ {
		if game.Ground[at] == 70 {
			return true
		}
	}
	return false
}

func shoveyRulesShoveyDigit(octet uint8) int32 {
	if octet >= 48 && octet <= 57 {
		return int32((octet - 48))
	}
	if octet >= 97 && octet <= 102 {
		return int32((octet - 97)) + 10
	}
	return -1
}

func shoveyRulesShoveyByte(text string, at int32) int32 {
	if at < 0 || int64((at+1)) >= int64(len(text)) {
		return -1
	}
	high := shoveyRulesShoveyDigit(text[at])
	low := shoveyRulesShoveyDigit(text[(at + 1)])
	if high < 0 || low < 0 {
		return -1
	}
	return (high * 16) + low
}

func terrain(kind int32) bool {
	return kind == 0 || kind == 12 || mossColor(kind) >= 0 || pitColor(kind) > 0 || kind == 60 || kind == 61 || (kind >= 63 && kind <= 65) || kind == 70 || kind == 76 || kind == 77 || kind == 78 || (kind >= 95 && kind <= 103) || (kind >= 162 && kind <= 164) || kind == 166
}

func isTile(kind int32) bool {
	return terrain(kind) || (kind >= 57 && kind <= 59) || (kind >= 66 && kind <= 69) || kind == 62 || kind == 71
}

func isDecoration(kind int32) bool {
	return kind == 0 || (kind >= 57 && kind <= 59) || (kind >= 135 && kind <= 138) || kind == 161 || blockingDecoration(kind) || kind == 141
}

func cosmeticTile(kind int32) bool {
	return kind == 0 || (kind >= 57 && kind <= 61) || kind == 77 || kind == 78 || materialFloor(kind) || kind == 162 || kind == 163
}

func defaultTile(kind int32) int32 {
	switch {
	case kind == 62:
		return 12
	case fish(kind):
		return 64
	case terrain(kind):
		return kind
	case kind == 7:
		return 77
	case kind == 148 || kind == 149:
		return 64
	default:
		return 0
	}
}

func loadData(game *ShoveyGame, level int32, data string) bool {
	if len(data) != 480 && len(data) != 960 && len(data) != 1440 {
		return false
	}
	*(game) = ShoveyGame{Level: level, Player: -1, Direction: 1, FinaleLevel: -1}
	for position := range int32(240) {
		kind := shoveyRulesShoveyByte(data, position*2)
		var tile int32
		if len(data) >= 960 {
			tile = shoveyRulesShoveyByte(data, 480+(position*2))
		} else {
			tile = defaultTile(kind)
		}
		if !cellKind(kind) || !isTile(tile) {
			return false
		}
		if fish(kind) && tile != 64 {
			return false
		}
		switch tile {
		case 62:
			game.Tiles[position] = 12
		case 71:
			game.Tiles[position] = 0
		default:
			game.Tiles[position] = tile
		}
		if !cosmeticTile(tile) {
			game.Ground[position] = tile
		}
		if len(data) == 1440 {
			decoration := shoveyRulesShoveyByte(data, 960+(position*2))
			if decoration >= 79 && decoration <= 81 {
				decoration = 0
			}
			if !isDecoration(decoration) {
				return false
			}
			game.Decorations[position] = decoration
		}
		game.LightFrom[position] = 4
		if kind == 10 {
			game.Player = position
		} else if shoveyRulesShoveyMovable(kind) {
			game.Objects[position] = kind
		} else {
			if kind == 71 && (game.Tiles[position] == 12 || solidDecor(game.Tiles[position])) {
				game.Ground[position] = 62
			} else if kind != 0 {
				game.Ground[position] = kind
			}
		}
		if game.Decorations[position] == 141 {
			if kind != 0 {
				return false
			}
			game.Objects[position] = 141
			game.Decorations[position] = 0
		}
		if blockingDecoration(game.Decorations[position]) {
			if kind != 0 {
				return false
			}
			game.Ground[position] = game.Decorations[position]
		}
	}
	{
		for position := range int32(240) {
			if game.Objects[position] != 19 {
				continue
			}
			for side := int32(2); side <= 3; side++ {
				neighbor := neighbor(position, side)
				if neighbor >= 0 && game.Objects[neighbor] == 19 {
					return false
				}
			}
		}
	}
	return game.Player >= 0
}

func doorOpen(game *ShoveyGame, position int32) bool {
	if game.Objects[position] != 0 {
		return true
	}
	color := mossColor(game.Ground[position])
	if color < 0 {
		return false
	}
	for at := int32(0); at <= 239; at++ {
		if buttonColor(game.Ground[at]) == color && game.Objects[at] != 0 {
			return true
		}
	}
	return false
}

func leversActive(game *ShoveyGame, color int32) bool {
	for _, kind := range game.Ground[:240:240] {
		if leverColor(kind) ==
			color && leverActive(kind) {
			return true
		}
	}
	return false
}

func toggleLevers(game *ShoveyGame, color int32) {
	active := !leversActive(game, color)
	for at := int32(0); at <= 239; at++ {
		kind := game.Ground[at]
		if leverColor(kind) == color && leverActive(kind) != active {
			if active {
				game.Ground[at] = kind + 1
			} else {
				game.Ground[at] = kind - 1
			}
		}
	}
}

func gateOpen(game *ShoveyGame, position int32) bool {
	if game.Objects[position] != 0 || game.Player == position {
		return true
	}
	color := gateColor(game.Ground[position])
	if color < 0 {
		return false
	}
	startsOpen := gateStartsOpen(game.Ground[position])
	if leversActive(game, color) {
		return !startsOpen
	}
	return startsOpen
}

func remaining(game *ShoveyGame) int32 {
	var remaining int32 = 0
	for at := int32(0); at <= 239; at++ {
		object := game.Objects[at]
		ground := game.Ground[at]
		if ballColor(object) > 0 || object == 19 || object == 28 || object == 40 || ground == 21 || ground == 56 || ground == 18 && !crate(object) || colorGoal(ground) && !goalDone(ground, object) || ground == 29 || ground == 30 || ground == 156 && !laserLit(game, at) {
			remaining++
		}
	}
	return remaining
}

func laserReflect(mirror int32, direction int32) int32 {
	if mirror == 150 {
		return 3 - direction
	}
	if direction%2 == 0 {
		return direction + 1
	}
	return direction - 1
}

func beamStops(game *ShoveyGame, at int32) bool {
	ground := game.Ground[at]
	if game.Objects[at] != 0 {
		return true
	}
	if mossColor(ground) >= 0 {
		return !doorOpen(game, at)
	}
	if gateColor(ground) >= 0 {
		return !gateOpen(game, at)
	}
	return ground == 12 || ground == 62 || ground == 63 || ground == 76 || (ground >= 95 && ground <= 98) || ground == 164 || blockingDecoration(ground) || closedDoor(ground) || lever(ground) || laserEmitter(ground) || shooter(ground) || ground == 34
}

func beamStep(game *ShoveyGame, at int32, direction *int32) int32 {
	if game.Ground[at] == 156 {
		return -1
	}
	next := neighbor(at, *(direction))
	if next < 0 {
		return -1
	}
	if game.Ground[next] == 156 {
		return next
	}
	mirror := game.Objects[next]
	if isMirror(mirror) {
		*direction = laserReflect(mirror, *(direction))
		return next
	}
	beamStopped := beamStops(game, next)
	if beamStopped {
		return int32(-1)
	}
	return next
}

func laserLit(game *ShoveyGame, receiver int32) bool {
	{
		for source := range int32(240) {
			emitter := game.Ground[source]
			if !laserEmitter(emitter) {
				continue
			}
			direction := emitter - 152
			at := source
			for range 961 {
				at = beamStep(game, at, &direction)
				if at < 0 {
					break
				}
				if at == receiver {
					return true
				}
			}
		}
	}
	return false
}

func beesCalm(game *ShoveyGame, position int32) bool {
	for side := int32(0); side <= 3; side++ {
		neighbor := neighbor(position, side)
		if neighbor >= 0 && game.Objects[neighbor] == 168 {
			return true
		}
	}
	return false
}

func shooterPhase(game *ShoveyGame, at int32) int32 {
	phase := game.LightFrom[at]
	if phase >= 0 && phase < 3 {
		return phase
	}
	return int32(0)
}

func enemyShotStops(game *ShoveyGame, at int32) bool {
	ground := game.Ground[at]
	if game.Objects[at] != 0 {
		return true
	}
	if mossColor(ground) >= 0 {
		return !doorOpen(game, at)
	}
	if gateColor(ground) >= 0 {
		return !gateOpen(game, at)
	}
	return ground == 12 || ground == 62 || ground == 63 || ground == 76 || (ground >= 95 && ground <= 98) || ground == 164 || blockingDecoration(ground) || closedDoor(ground) || lever(ground) || laserEmitter(ground) || ground == 156 || shooter(ground) || ground == 34
}

func shootersStep(game *ShoveyGame) {
	if game.Won || game.Lost {
		return
	}
	{
		for source := range int32(240) {
			kind := game.Ground[source]
			if !shooter(kind) {
				continue
			}
			phase := shooterPhase(game, source) + 1
			if phase < 3 {
				game.LightFrom[source] = phase
				continue
			}
			game.LightFrom[source] = 0
			direction := kind - 169
			at := neighbor(source, direction)
			for at >= 0 && !enemyShotStops(game, at) {
				if at == game.Player {
					game.Lost = true
					break
				}
				at = neighbor(at, direction)
			}
		}
	}
}

func floorAllows(game *ShoveyGame, position int32, object int32) bool {
	if position < 0 || position >= 240 {
		return false
	}
	kind := game.Ground[position]
	if kind == 167 {
		return object != 168 && beesCalm(game, position)
	}
	if animal(kind) {
		return false
	}
	player := object == 10
	if closedDoor(kind) {
		return player
	}
	if openDoor(kind) {
		return true
	}
	if kind == 0 || buttonColor(kind) >= 0 || kind == 18 || kind == 20 || kind == 29 || kind == 30 || kind == 31 || kind == 41 || kind == 42 || kind == 43 {
		return true
	}
	if mossColor(kind) >= 0 {
		return doorOpen(game, position)
	}
	if gateColor(kind) >= 0 {
		return gateOpen(game, position)
	}
	if decorFloor(kind) || kind == 70 || kind == 71 {
		return true
	}
	if drop(kind) {
		return player
	}
	arrow := arrow(kind)
	if arrow >= 0 {
		return shoveyEnter < 0 || shoveyEnter == arrow
	}
	if colorPortal(kind) {
		return player
	}
	pit := pitColor(kind)
	if pit > 0 {
		return player || ballColor(object) == pit
	}
	if paintColor(kind) > 0 {
		return player || ballColor(object) > 0
	}
	if colorGoal(kind) {
		return player || colorBlock(object)
	}
	if kind == 26 {
		return player && (game.Powers&8) == 0
	}
	if kind == 149 {
		return true
	}
	if kind == 7 || kind == 148 || kind == 8 || kind == 11 || kind == 21 || kind == 56 || kind == 25 || kind == 27 || kind == 33 || kind == 35 {
		return player
	}
	return false
}

func canEnter(game *ShoveyGame, position int32, object int32) bool {
	return position >= 0 && position < 240 && game.Objects[position] == 0 && floorAllows(game, position, object)
}

func push(game *ShoveyGame, from int32, direction int32) bool {
	object := game.Objects[from]
	to := neighbor(from, direction)
	if !shoveyRulesShoveyMovable(object) || object == 40 || to == game.Player {
		return false
	}
	if object == 72 && to >= 0 && game.Ground[to] == 62 && game.Objects[to] == 0 {
		game.Objects[from] = 0
		game.Ground[to] = 0
		game.Tiles[to] = 0
		return true
	}
	if crate(object) && to >= 0 && game.Ground[to] == 64 && game.Objects[to] == 0 {
		game.Objects[from] = 0
		game.Ground[to] = 149
		return true
	}
	shoveyEnter = direction
	allowed := canEnter(game, to, object)
	shoveyEnter = -1
	if !allowed {
		return false
	}
	ground := game.Ground[to]
	game.Objects[from] = 0
	if ground == 42 {
		game.Ground[to] = 23
	}
	if pitColor(ground) == ballColor(object) && ballColor(object) > 0 {
		return true
	}
	paint := paintColor(ground)
	if paint > 0 && ballColor(object) > 0 {
		object = ballForColor(paint)
		game.Ground[to] = 0
	}
	if colorBlock(object) {
		var last int32
		if object <= 38 {
			last = int32(38)
		} else {
			last = int32(55)
		}
		first := last - 2
		var nextObject int32
		if object == last {
			nextObject = first
		} else {
			nextObject = object + 1
		}
		object = nextObject
	}
	game.Objects[to] = object
	if object == 19 {
		touching := false
		for side := int32(0); side <= 3; side++ {
			neighbor := neighbor(to, side)
			if neighbor >= 0 && game.Objects[neighbor] == 19 {
				touching = true
				game.Objects[neighbor] = 0
			}
		}
		if touching {
			game.Objects[to] = 0
		}
	}
	return true
}

func shadowAdvance(game *ShoveyGame, direction int32) {
	var shadow int32 = -1
	for at := int32(0); at <= 239; at++ {
		if game.Objects[at] == 40 {
			shadow = at
			break
		}
	}
	if shadow < 0 {
		return
	}
	to := neighbor(shadow, (direction+2)%4)
	if to >= 0 && game.Objects[to] == 0 && game.Ground[to] == 0 {
		game.Objects[shadow] = 0
		shadow = to
		game.Objects[shadow] = 40
	}
	if shadow == game.Player {
		game.Objects[shadow] = 0
	}
}

func sensor(game *ShoveyGame, position int32) {
	another := false
	for at := range int32(240) {
		if at != position && game.Ground[at] == 41 {
			another = true
		}
	}
	if !another {
		game.Ground[position] = 41
		return
	}
	for at := range int32(240) {
		if at == position || game.Ground[at] == 41 {
			if game.Objects[at] == 0 {
				game.Ground[at] = int32(23)
			} else {
				game.Ground[at] = int32(42)
			}
		}
	}
}

func step(game *ShoveyGame, direction int32) bool {
	to := neighbor(game.Player, direction)
	if to < 0 {
		return false
	}
	if lever(game.Ground[to]) {
		toggleLevers(game, leverColor(game.Ground[to]))
		game.Moves++
		shootersStep(game)
		return true
	}
	if game.Ground[to] == 34 && game.Keys > 0 {
		game.Keys--
		game.Ground[to] = 0
		return true
	}
	shoveyEnter = direction
	entered := floorAllows(game, to, 10)
	shoveyEnter = -1
	if !entered {
		return false
	}
	from := game.Player
	if game.Objects[to] != 0 && game.Objects[to] != 40 && !push(game, to, direction) {
		return false
	}
	kind := game.Ground[to]
	if closedDoor(kind) {
		game.Ground[to] = kind + 1
	}
	game.Player = to
	shadowAdvance(game, direction)
	if kind == 8 || colorPortal(kind) {
		var destination int32 = -1
		for x := range int32(12) {
			for y := range int32(20) {
				at := (y * 12) + x
				if at != to && game.Ground[at] == kind && game.Objects[at] == 0 {
					destination = at
					break
				}
			}
			if destination >= 0 {
				break
			}
		}
		if destination >= 0 {
			to = destination
			game.Player = to
			shadowAdvance(game, direction)
			game.Teleports++
		}
	}
	game.Player = to
	game.Moves++
	if from != to && game.Ground[from] == 71 {
		game.Ground[from] = 65
	}
	if drop(kind) {
		game.Lost = true
	}
	if kind == 11 {
		game.Powers = game.Powers | 1
	}
	if kind == 25 {
		game.Powers = game.Powers | 2
		game.Ground[to] = 0
	}
	if kind == 26 {
		game.Powers = game.Powers | 8
		game.Ground[to] = 0
	}
	if kind == 35 {
		game.Powers = game.Powers | 16
		game.Ground[to] = 0
	}
	if kind == 21 || kind == 56 {
		game.Ground[to] = 0
	}
	if kind == 33 {
		game.Keys++
		game.Ground[to] = 0
	}
	if kind == 27 {
		if (game.Powers & 4) != 0 {
			game.Lost = true
		} else {
			game.Powers = game.Powers | 4
		}
	}
	if kind == 20 || kind == 41 {
		sensor(game, to)
	}
	if kind == 42 {
		game.Ground[to] = 23
	}
	if game.Ground[to] == 0 && (game.Powers&1) != 0 {
		game.Ground[to] = 11
	}
	if home(kind) && remaining(game) == 0 {
		game.Won = true
	}
	shootersStep(game)
	return true
}

func move(game *ShoveyGame, direction int32) bool {
	if direction < 0 || direction > 3 || game.Won || game.Lost || game.Level == game.FinaleLevel {
		return false
	}
	if (game.Powers & 2) != 0 {
		direction = (direction + 2) % 4
	}
	game.Direction = direction
	slide := (game.Powers & 16) != 0
	ahead := neighbor(game.Player, direction)
	pushing := ahead >= 0 && (game.Objects[ahead] != 0 && game.Objects[ahead] != 40 || lever(game.Ground[ahead]))
	changed := step(game, direction)
	if changed && !pushing {
		var visited [240]bool
		for !game.Won && !game.Lost && !visited[game.Player] {
			if !slide && game.Ground[game.Player] != 70 {
				break
			}
			visited[game.Player] = true
			next := neighbor(game.Player, direction)
			stop := next >= 0 && (game.Objects[next] != 0 && game.Objects[next] != 40 || lever(game.Ground[next]))
			if !step(game, direction) || stop {
				break
			}
		}
	}
	return changed
}

func moveFrames(start *ShoveyGame, direction int32, frames []ShoveyGame) int32 {
	if len(frames) < 2 {
		return 0
	}
	game := *(start)
	if direction < 0 || direction > 3 || game.Won || game.Lost || game.Level == game.FinaleLevel {
		return 0
	}
	if (game.Powers & 2) != 0 {
		direction = (direction + 2) % 4
	}
	game.Direction = direction
	slide := (game.Powers & 16) != 0
	ahead := neighbor(game.Player, direction)
	pushing := ahead >= 0 && (game.Objects[ahead] != 0 && game.Objects[ahead] != 40 || lever(game.Ground[ahead]))
	var count int32 = 0
	if !step(&game, direction) {
		return 0
	}
	frames[count] = game
	count++
	if !pushing {
		var visited [240]bool
		for !game.Won && !game.Lost && !visited[game.Player] {
			if !slide && game.Ground[game.Player] != 70 {
				break
			}
			visited[game.Player] = true
			next := neighbor(game.Player, direction)
			stop := next >= 0 && (game.Objects[next] != 0 && game.Objects[next] != 40 || lever(game.Ground[next]))
			if !step(&game, direction) {
				break
			}
			if int64(count) < int64(len(frames)) {
				count++
			}
			frames[(count - 1)] = game
			if stop {
				break
			}
		}
	}
	return count
}

func shotStops(game *ShoveyGame, at int32) bool {
	ground := game.Ground[at]
	object := game.Objects[at]
	if object == 28 {
		return false
	}
	return ballColor(object) > 0 || crate(object) || object == 19 || colorBlock(object) || object == 72 || ground == 12 || solidDecor(ground) || mossColor(ground) >= 0 || laserEmitter(ground) || ground == 156 || shooter(ground) || ground == 26 || ground == 33 || ground == 34 || gateColor(ground) >= 0 || closedDoor(ground) || lever(ground)
}

func fire(game *ShoveyGame) bool {
	if game.Won || game.Lost || game.Level == game.FinaleLevel || (game.Powers&8) == 0 {
		return false
	}
	game.Powers = game.Powers & (-9)
	at := neighbor(game.Player, game.Direction)
	for at >= 0 && !shotStops(game, at) {
		if game.Objects[at] == 28 {
			game.Objects[at] = 0
		}
		at = neighbor(at, game.Direction)
	}
	game.Moves++
	shootersStep(game)
	return true
}

func animalMix(value uint32) uint32 {
	mixed := (value ^ (value >> 16)) * 2146121005
	mixed = (mixed ^ (mixed >> 15)) * 2221713035
	return mixed ^ (mixed >> 16)
}

func animalsTick(game *ShoveyGame) bool {
	if game.Won || game.Lost {
		return false
	}
	var seed uint32 = 2654435769
	for at := range int32(240) {
		if animal(game.Ground[at]) {
			seed = animalMix(seed ^ uint32((((at * 137) + (game.Ground[at] * 17)) + game.LightFrom[at])))
		}
	}
	var visited [240]bool
	for at := range int32(240) {
		visited[at] = false
	}
	moved := false
	{
		for at := range int32(240) {
			kind := game.Ground[at]
			if visited[at] || !animal(kind) {
				continue
			}
			aquatic := fish(kind)
			direction := game.LightFrom[at]
			var choices [4]int32
			var count int32 = 0
			var reverse int32 = -1
			{
				for facing := range int32(4) {
					to := neighbor(at, facing)
					if to < 0 || to == game.Player || game.Objects[to] != 0 || visited[to] {
						continue
					}
					if aquatic {
						if game.Ground[to] != 64 || game.Tiles[to] != 64 {
							continue
						}
					} else if game.Ground[to] != 0 {
						continue
					}
					if direction >= 0 && direction <= 3 && facing == (direction+2)%4 {
						reverse = facing
						continue
					}
					choices[count] = facing
					count++
				}
			}
			if count == 0 && reverse >= 0 {
				choices[0] = reverse
				count = 1
			}
			if count == 0 {
				continue
			}
			choice := animalMix(seed^uint32((((at+1)*131)+(kind*7)))) % uint32(count)
			facing := choices[int32(choice)]
			to := neighbor(at, facing)
			if aquatic {
				game.Ground[at] = int32(64)
			} else {
				game.Ground[at] = int32(0)
			}
			game.LightFrom[at] = 4
			game.Ground[to] = kind
			game.LightFrom[to] = facing
			visited[to] = true
			moved = true
		}
	}
	return moved
}

func tick(game *ShoveyGame) bool {
	if game.Won || game.Lost || game.Level == game.FinaleLevel {
		return false
	}
	moved := blocksTick(game)
	return animalsTick(game) || moved
}

func blocksTick(game *ShoveyGame) bool {
	if game.Won || game.Lost || game.Level == game.FinaleLevel {
		return false
	}
	var occupied [240]bool
	var reserved [240]bool
	for at := range int32(240) {
		occupied[at] = false
		reserved[at] = false
	}
	for at := range int32(240) {
		if game.Ground[at] == 29 {
			occupied[at] = true
		}
	}
	moved := false
	{
		for block := range int32(240) {
			if !occupied[block] {
				continue
			}
			direction := game.LightFrom[block]
			if direction == 4 {
				direction = 2
			}
			to := neighbor(block, direction)
			if to < 0 || occupied[to] || reserved[to] || game.Objects[to] != 0 || (game.Ground[to] != 30 && game.Ground[to] != 31) {
				to = -1
			}
			if to < 0 {
				order := ShoveyRulesTable0
				if direction == 1 || direction == 3 {
					order[0] = 2
					order[1] = 0
					order[2] = 3
					order[3] = 1
				}
				for terrain := int32(30); terrain < int32(32); terrain++ {
					for _, next := range order {
						neighbor := neighbor(block, next)
						if neighbor >= 0 && !occupied[neighbor] && !reserved[neighbor] && game.Objects[neighbor] == 0 && game.Ground[neighbor] == terrain {
							game.LightFrom[block] = next
							break
						}
					}
					if game.LightFrom[block] != 4 && game.LightFrom[block] != direction {
						break
					}
				}
				if game.LightFrom[block] == direction {
					game.Ground[block] = 31
				}
				moved = true
				continue
			}
			game.Ground[block] = 31
			game.Ground[to] = 29
			game.LightFrom[block] = 4
			game.LightFrom[to] = direction
			reserved[to] = true
			moved = true
		}
	}
	return moved
}

func rulesCell(trace string, at int32, cell int32) bool {
	if at < 0 || int64((at+1)) >= int64(len(trace)) || cell < 0 || cell >= 240 {
		return false
	}
	return shoveyRulesShoveyByte(trace, at) == cell
}

func rulesFrame(trace string, traceAt *int32, previous *ShoveyGame, next *ShoveyGame) bool {
	entrance := neighbor(previous.Player, next.Direction)
	if next.Teleports > previous.Teleports && entrance >= 0 && (previous.Ground[entrance] == 8 || colorPortal(previous.Ground[entrance])) {
		if !rulesCell(trace, *(traceAt), entrance) {
			return false
		}
		(*traceAt) += 2
		if !rulesCell(trace, *(traceAt), next.Player) {
			return false
		}
		(*traceAt) += 2
	} else if previous.Player != next.Player {
		if !rulesCell(trace, *(traceAt), next.Player) {
			return false
		}
		(*traceAt) += 2
	}
	*(previous) = *(next)
	return true
}

func rulesVerify(level int32, entries string, actions string, trace string, moves int32) bool {
	if level < 1 || level > 4096 || len(actions) < 1 || len(actions) > 60000 || len(trace) < 2 || len(trace) > 240000 || int64(len(trace))%2 != 0 || moves < 1 {
		return false
	}
	var game ShoveyGame
	if !loadData(&game, level, entries) {
		return false
	}
	var traceAt int32 = 0
	if !rulesCell(trace, traceAt, game.Player) {
		return false
	}
	traceAt += 2
	var frames [241]ShoveyGame
	for index := int64(0); index < int64(len(actions)); index++ {
		action := actions[index]
		before := game
		var count int32 = 1
		if action >= 48 && action <= 51 {
			direction := int32((action - 48))
			if (before.Powers&16) != 0 || before.Ground[before.Player] == 70 || hasIce(&before) {
				count = moveFrames(&game, direction, frames[:241:241])
				if count == 0 {
					move(&game, direction)
					frames[0] = game
				} else {
					game = frames[(count - 1)]
				}
			} else {
				move(&game, direction)
				frames[0] = game
			}
		} else if action == 102 {
			fire(&game)
			frames[0] = game
		} else if action == 116 {
			tick(&game)
			frames[0] = game
		} else {
			return false
		}
		previous := before
		for _, next := range frames[0:count:count][:] {
			if !rulesFrame(trace, &traceAt, &previous, &next) {
				return false
			}
		}
	}
	return int64(traceAt) == int64(len(trace)) && game.Moves == moves && game.Won && !game.Lost
}

var ShoveyRulesTable0 = [4]int32{3, 1, 2, 0}
