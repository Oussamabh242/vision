package types

type TableItem struct {
	Name string `db:"table_name"`
	Rows int
}

type QueryParams struct {
	Sort string
	Dir  string

	Page int
	Size int
}
