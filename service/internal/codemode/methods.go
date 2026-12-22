// Package codemode is the engine-independent part of the MCP server's "code mode", where an AI
// assistant submits JavaScript that calls the SickRock API. It decides which API methods scripts
// may call (methods.go), describes them (spec.go), carries their calls to the API as the script's
// caller (bridge.go), and limits how often and how many scripts run (admission.go).
//
// The API's own checks (RBAC, API key scope, table grants) always apply. The method list only
// takes more away.
package codemode

import (
	"github.com/jamesread/SickRock/internal/iam"

	sickrockpbconnect "github.com/jamesread/SickRock/gen/sickrockpbconnect"
)

// allowedMethods are the API methods scripts may call. A new RPC is refused until it is listed here
// or in refusedMethods; a test fails until then.
var allowedMethods = setOf(
	"Ping", "GetSystemInfo", "GetMyPermissionsAudit",
	// Items
	"ListItems", "GetItem", "CreateItem", "EditItem", "DeleteItem", "AddItemQuantity",
	"GetMostRecentlyViewed", "GetTickListState", "SetTickListCompletion", "ClearTickListState",
	"ListRollups", "RunRollup",
	// Tables and their structure
	"GetTableConfigurations", "GetDatabaseTables", "GetTableStructure", "GetTableAccess",
	"CreateTable", "CreateTableConfiguration", "AddTableColumn", "ChangeColumnName",
	"CreateForeignKey", "GetForeignKeys", "DeleteForeignKey", "UpdateTableRelation",
	"SetItemPageLayout", "SetItemFieldGroups", "SetColumnDisplaySettings", "SetTableRowLabels",
	"SetTableDefaultExportView",
	"GetConditionalFormattingRules", "CreateConditionalFormattingRule",
	"UpdateConditionalFormattingRule", "DeleteConditionalFormattingRule",
	// Views, navigation and dashboards
	"CreateTableView", "UpdateTableView", "GetTableViews", "DeleteTableView",
	"SetUserDefaultTableView", "SetTableDefaultView",
	"GetNavigation", "GetNavigationLinks", "SetWorkflowNavigationMembers",
	"GetDashboards", "CreateDashboard", "GetDashboardComponentRules", "CreateDashboardComponentRule",
	"GetUserBookmarks", "CreateUserBookmark", "DeleteUserBookmark", "GetHomeLayout", "SetHomeLayout",
	// Calendars, notifications and health
	"GetReadOnlyCalendarExport", "ListAccessibleReadOnlyExports", "ListRssCalendarFeeds", "GetRssCalendarFeed",
	"ListNotifiableUsers", "NotifyUsers", "GetNotificationEvents",
	"ListHealthIssues", "GetHealthSummary", "RunHealthChecks", "AcknowledgeHealthIssue",
)

const (
	reasonCredentials = "it handles sign-in or credentials"
	reasonIAM         = "it manages users or access rights"
	reasonOutbound    = "it can make the server contact an address the script chooses"
	reasonDataLoss    = "it can destroy a whole column of data"
	reasonBrowser     = "it only makes sense in the web UI"
)

// refusedMethods are the API methods scripts may never call, with the reason they are given.
var refusedMethods = map[string]string{
	"Login": reasonCredentials, "Logout": reasonCredentials, "ValidateToken": reasonCredentials,
	"ResetUserPassword": reasonCredentials, "ChangePassword": reasonCredentials,
	"GenerateDeviceCode": reasonCredentials, "ClaimDeviceCode": reasonCredentials,
	"CheckDeviceCode": reasonCredentials, "GetDeviceCodeSession": reasonCredentials,
	"CreateAPIKey": reasonCredentials, "GetAPIKeys": reasonCredentials, "UpdateAPIKey": reasonCredentials,
	"DeleteAPIKey": reasonCredentials, "DeactivateAPIKey": reasonCredentials,

	"ListUsers": reasonIAM, "GetUser": reasonIAM, "CreateUser": reasonIAM, "DeleteUser": reasonIAM,
	"ListRbacPermissions": reasonIAM, "ListRbacRoles": reasonIAM, "CreateRbacRole": reasonIAM,
	"UpdateRbacRole": reasonIAM, "DeleteRbacRole": reasonIAM, "GetUserRbacRoles": reasonIAM,
	"GetUserEffectiveRoleGrants": reasonIAM, "GetUserGroupRbacRoles": reasonIAM,
	"SetUserGroupRbacRoles": reasonIAM, "ListGroupTableRoleGrants": reasonIAM,
	"SetGroupTableRoleGrants": reasonIAM, "ListTableShareGrants": reasonIAM, "SetTableShareGrants": reasonIAM,
	"GetRbacRoleUsers": reasonIAM, "GetRbacRoleGroups": reasonIAM, "ListUserGroups": reasonIAM,
	"CreateUserGroup": reasonIAM, "DeleteUserGroup": reasonIAM, "GetUserGroupMembers": reasonIAM,
	"SetUserGroupMembers": reasonIAM,

	"SaveRssCalendarFeed": reasonOutbound, "DeleteRssCalendarFeed": reasonOutbound,
	"RefreshRssCalendarFeed": reasonOutbound, "PreviewRssCalendarFeed": reasonOutbound,
	"GetUserNotificationChannels": reasonOutbound, "CreateUserNotificationChannel": reasonOutbound,
	"UpdateUserNotificationChannel": reasonOutbound, "DeleteUserNotificationChannel": reasonOutbound,
	"SendTestNotification": reasonOutbound, "GetUserNotificationSubscriptions": reasonOutbound,
	"CreateUserNotificationSubscription": reasonOutbound, "DeleteUserNotificationSubscription": reasonOutbound,

	"DropColumn": reasonDataLoss, "ChangeColumnType": reasonDataLoss,

	"Init": reasonBrowser, "UploadImage": reasonBrowser, "SetDisplayName": reasonBrowser,
	"GetUIUsageSettings": reasonBrowser, "SetUIUsageTracking": reasonBrowser,
	"RecordUIUsage": reasonBrowser, "ClearUIUsageLog": reasonBrowser,
}

func setOf(names ...string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
}

func procedure(method string) string { return "/" + sickrockpbconnect.SickRockName + "/" + method }

func isWrite(method string) bool { return !iam.IsReadProcedure(procedure(method)) }
