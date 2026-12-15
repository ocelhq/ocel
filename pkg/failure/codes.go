package failure

type Code string

const (
	InvalidUsage     Code = "invalid_usage"
	InvalidConfig    Code = "invalid_config"
	InvalidDirectory Code = "invalid_directory"
	FilesUnavailable Code = "files_unavailable"
	Interrupted      Code = "interrupted"

	ConfirmationRequired Code = "confirmation_required"
	NotConfirmed         Code = "not_confirmed"

	NoProvider      Code = "no_provider"
	UnknownProvider Code = "unknown_provider"

	ComputeUnsupported Code = "compute_unsupported"

	FrameworkNotFound    Code = "framework_not_found"
	FrameworkAmbiguous   Code = "framework_ambiguous"
	FrameworkUnsupported Code = "framework_unsupported"
	EntrypointNotFound   Code = "entrypoint_not_found"

	NodeMissing              Code = "node_missing"
	DependenciesMissing      Code = "dependencies_missing"
	BuildFailed              Code = "build_failed"
	NativeModuleIncompatible Code = "native_module_incompatible"

	NameTaken        Code = "name_taken"
	RuntimeRefused   Code = "runtime_refused"
	ReleaseTooLarge  Code = "release_too_large"
	VariablesRefused Code = "variables_refused"
	ReleaseRefused   Code = "release_refused"
	ReleaseNotFound  Code = "release_not_found"
	AppUnhealthy     Code = "app_unhealthy"

	DomainTaken      Code = "domain_taken"
	DomainInUse      Code = "domain_in_use"
	DomainUnverified Code = "domain_unverified"

	NotSignedIn         Code = "not_signed_in"
	RegionMissing       Code = "region_missing"
	PermissionMissing   Code = "permission_missing"
	LimitReached        Code = "limit_reached"
	PlatformBusy        Code = "platform_busy"
	PlatformUnavailable Code = "platform_unavailable"
)
