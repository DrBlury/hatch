// Package brand draws Hatch's terminal mark. The CLI and the animated
// README use the same lettering, capsule geometry and motion cycle.
package brand

// Mask uses square pixels. Two vertical pixels fit one terminal cell.
var Mask = [...]string{
	"##   ##                            ##     ",
	"##   ##             ##             ##     ",
	"##   ##   #####   ######   #####   ## ### ",
	"##   ##   ######  ######  #######  #######",
	"#######       ##    ##    ##    #  ###  ##",
	"#######   ######    ##    ##       ##   ##",
	"##   ##  ##   ##    ##    ##       ##   ##",
	"##   ##  ##   ##    ##    ##    #  ##   ##",
	"##   ##  #######    ####  #######  ##   ##",
	"##   ##   #### #     ###   #####   ##   ##",
}

// Dark and Light index the same surfaces on contrasting backgrounds.
var Dark = [...]string{
	"", "#3B323C", "#67565A", "#928283", "#B7ACAA", "#E1D6CE", "#FFF4E4",
	"#74361F", "#B75121", "#F06922", "#FF913D", "#FFBA68", "#FFE5AC", "#FFFDF0",
}
var Light = [...]string{
	"", "#E6D9D5", "#B5A39F", "#8F817E", "#6D5E5C", "#443938", "#252126",
	"#EAA984", "#D47C4A", "#C45516", "#A53809", "#873416", "#7A2B0D", "#3D2314",
}

// Cell uses printable ASCII. Shade zero is transparent.
type Cell struct {
	Char  byte
	Shade int
}

func textured(value float64) Cell {
	const marks = ".:+x#%@"
	index := min(len(marks)-1, max(0, int(value*7)))
	return Cell{marks[index], max(1, index)}
}
