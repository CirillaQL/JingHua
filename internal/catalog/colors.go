package catalog

import (
	"errors"
	"fmt"
	"math/rand/v2"

	"github.com/CirillaQL/JingHua/locales"
	"github.com/egoist/mygo/plugins/sqlite"
)

// Palette is the colors that new tags get, as 0xRRGGBB. The page has the same
// ones, to pick from (tagPalette in src/model.ts).
var Palette = [...]int64{
	0xffc3d5, 0xffc6ba, 0xfdcda6, 0xebd69f, 0xd1dfa8, 0xb5e6be,
	0xa0e8d9, 0x9ce6f3, 0xabdfff, 0xc4d6ff, 0xdfcdff, 0xf5c6ef,
}

// AnyColor asks for a random color of Palette.
const AnyColor = -1

// newColor returns color, or a random one for AnyColor: one of those that the
// fewest tags have, for few tags to look the same.
func newColor(tx *sqlite.Tx, color int64) (int64, error) {
	if color != AnyColor {
		if color < 0 || color > 0xffffff {
			return 0, fmt.Errorf("no color %#x", color)
		}
		return color, nil
	}
	rows, err := tx.Query("SELECT color, count(*) FROM tags GROUP BY color")
	if err != nil {
		return 0, err
	}
	used := map[int64]int64{}
	for _, v := range rows.Values {
		used[v[0].(int64)] = v[1].(int64)
	}
	var least []int64
	for _, c := range Palette {
		if len(least) > 0 && used[c] < used[least[0]] {
			least = nil
		}
		if len(least) == 0 || used[c] == used[least[0]] {
			least = append(least, c)
		}
	}
	return least[rand.IntN(len(least))], nil
}

// SetTagColor gives the tag name a color, or a random one for AnyColor.
func (c *Catalog) SetTagColor(name string, color int64) error {
	return c.change(name, func(tx *sqlite.Tx, name string) error {
		color, err := newColor(tx, color)
		if err != nil {
			return err
		}
		res, err := tx.Execute("UPDATE tags SET color = ?, kept = 1 WHERE name = ?", color, name)
		if err == nil && res.Changes == 0 {
			err = errors.New(locales.ErrTagGone())
		}
		return err
	})
}
