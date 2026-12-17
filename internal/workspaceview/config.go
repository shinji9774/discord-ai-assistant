package workspaceview

// Config は /page と /table の調整値。
type Config struct {
	TableRows int `yaml:"table_rows" validate:"min=1"`
}
