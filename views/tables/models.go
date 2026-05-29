package tables

type TableItem struct {
	Name string
	Rows int
}

type GridModel struct {
	Table       string
	Columns     []string
	Rows        [][]string
	PrimaryKeys []string

	Sort string
	Dir  string

	Page  int
	Size  int
	Total int
}

func (g GridModel) TotalPages() int {
	if g.Size <= 0 {
		return 1
	}
	pages := (g.Total + g.Size - 1) / g.Size
	if pages < 1 {
		return 1
	}
	return pages
}

func (g GridModel) HasPrev() bool { return g.Page > 1 }
func (g GridModel) HasNext() bool { return g.Page < g.TotalPages() }
