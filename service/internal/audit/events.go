package audit

const (
	EventLogin       = "auth.login"
	EventLoginFailed = "auth.login_failed"
	EventLogout      = "auth.logout"
	EventTableView   = "table.view"
	EventTableInsert = "table.insert"
	EventTableEdit   = "table.edit"
	EventTableDelete = "table.delete"
	EventTableDenied = "table.denied"
	EventExportView  = "export.view"
	// EventActivityLogBundle is an administrator downloading the activity log bundle.
	EventActivityLogBundle = "activity_log_bundle.download"
)

const TableConfiguration = "table_logs"
