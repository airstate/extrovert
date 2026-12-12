// Command gen regenerates the go-jet table and model code under db/gen/extrovert.
// go-jet reads a live database, not migration SQL, so this migrates a throwaway
// SQLite file with the same embedded migrations the server runs and generates from
// it. The output therefore always matches the migrations, and no server is needed.
//
// Run from core/ after changing a migration, then commit the result:
//
//	go run ./db/gen
package main

import (
	"database/sql"
	"os"
	"path/filepath"

	"core/db"
	"core/logging"

	"github.com/go-jet/jet/v2/generator/metadata"
	"github.com/go-jet/jet/v2/generator/sqlite"
	"github.com/go-jet/jet/v2/generator/template"
	sqlitedialect "github.com/go-jet/jet/v2/sqlite"
	"github.com/rs/zerolog/log"

	_ "modernc.org/sqlite"
)

const (
	destDir = "./db/gen"
	// The schema dir is pinned, so import paths (core/db/gen/extrovert/table) never move.
	schemaDir = "extrovert"
)

// goose's bookkeeping table is not part of the application schema.
var skippedTables = map[string]bool{"goose_db_version": true, "sqlite_sequence": true}

func main() {
	logging.Init()

	scratch, err := os.MkdirTemp("", "extrovert-jet-")
	if err != nil {
		log.Fatal().Err(err).Msg("create scratch dir")
	}
	defer os.RemoveAll(scratch)

	conn, err := sql.Open("sqlite", filepath.Join(scratch, db.FileName))
	if err != nil {
		log.Fatal().Err(err).Msg("open scratch database")
	}
	defer conn.Close()
	if err := db.Migrate(conn); err != nil {
		log.Fatal().Err(err).Msg("migrate scratch database")
	}

	// Remove the previous output first, so a dropped table's files don't linger.
	if err := os.RemoveAll(filepath.Join(destDir, schemaDir)); err != nil {
		log.Fatal().Err(err).Msg("clear previous output")
	}

	tmpl := template.Default(sqlitedialect.Dialect).
		UseSchema(func(schema metadata.Schema) template.Schema {
			return template.DefaultSchema(schema).
				UsePath(schemaDir).
				UseModel(template.DefaultModel().
					UseTable(func(table metadata.Table) template.TableModel {
						model := template.DefaultTableModel(table)
						model.Skip = skippedTables[table.Name]
						return model
					})).
				UseSQLBuilder(template.DefaultSQLBuilder().
					UseTable(func(table metadata.Table) template.TableSQLBuilder {
						builder := template.DefaultTableSQLBuilder(table)
						builder.Skip = skippedTables[table.Name]
						return builder
					}))
		})

	if err := sqlite.GenerateDB(conn, destDir, tmpl); err != nil {
		log.Fatal().Err(err).Msg("generate")
	}
	log.Info().Str("dir", filepath.Join(destDir, schemaDir)).Msg("generated jet code")
}
