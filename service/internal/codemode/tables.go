package codemode

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// TableLookup returns the database and physical table behind a table configuration.
type TableLookup func(ctx context.Context, tableConfiguration string) (database, table string, err error)

// secretTables hold credentials or sessions. Scripts may neither read nor write them.
var secretTables = setOf(
	"api_keys", "api_key_permissions", "api_key_resources", "device_codes", "sessions", "user_accounts",
	"user_notification_channels", "table_api_keys", "table_sessions", "table_users",
)

// readOnlyTables decide who has access to what, or what the server connects to. Writing to them as
// ordinary rows would get around refusedMethods and secretTables.
var readOnlyTables = setOf(
	"table_configurations", "rss_calendar_feeds", "read_only_calendar_exports", "audit_logs",
	"rbac_group_roles", "rbac_permissions", "rbac_resource_grants", "rbac_role_permissions", "rbac_roles",
	"rbac_table_group_roles", "user_groups", "user_group_memberships", "user_notification_subscriptions",
)

// systemDatabases belong to the database server.
var systemDatabases = setOf("mysql", "information_schema", "performance_schema", "sys")

// tableConfigurationFields are the request fields that name a table configuration.
var tableConfigurationFields = []string{
	"pageId", "page_id", "tcName", "tc_name", "tableName", "table_name", "tableConfiguration", "table_configuration",
	"sourceTable", "source_table", "referencedTable", "referenced_table",
}

// plainName matches table names that mean the same to us and to SQL: no quotes, dots, spaces or
// letters that a database collation could treat as equal to others.
var plainName = regexp.MustCompile(`^[A-Za-z0-9_$-]*$`)

// checkTables refuses a call that touches a protected table. It looks at the physical table, as any
// number of table configurations, with any names, can show the same one.
func checkTables(ctx context.Context, lookup TableLookup, method string, params map[string]any) error {
	// CreateTable and CreateTableConfiguration name a physical table.
	if err := checkPhysicalTable(method, stringField(params, "database"), stringField(params, "table")); err != nil {
		return err
	}
	for _, field := range tableConfigurationFields {
		name := stringField(params, field)
		if name == "" {
			continue
		}
		if err := checkTableConfiguration(ctx, lookup, method, name); err != nil {
			return err
		}
	}
	return nil
}

func checkTableConfiguration(ctx context.Context, lookup TableLookup, method, name string) error {
	database, table, err := lookup(ctx, name)
	if err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	return checkPhysicalTable(method, database, table)
}

func checkPhysicalTable(method, database, table string) error {
	if !plainName.MatchString(database + table) {
		return fmt.Errorf("%s: scripts can only use tables with plain names", method)
	}
	database, table = strings.ToLower(database), strings.ToLower(table)
	if isSecretTable(database, table) {
		return fmt.Errorf("%s: scripts may not use the table %s", method, table)
	}
	if readOnlyTables[table] && isWrite(method) {
		return fmt.Errorf("%s: scripts may not change the table %s", method, table)
	}
	return nil
}

func isSecretTable(database, table string) bool {
	return secretTables[table] || systemDatabases[database] || strings.HasPrefix(table, "sqlite_")
}

func stringField(params map[string]any, name string) string {
	s, _ := params[name].(string)
	return s
}
