// Package icons is the set of icons a block may show: a facts item, a stats
// tile, a details row or a link. Names, never markup or URLs, so an app
// can't draw outside ex's set.
//
// This file is the one list. tygo mirrors these constants into
// src/types/generated-icons.ts, the client's BlockIconName is built from
// that mirror, and its drawing table (StatusBlocks.tsx) must name every one
// of them: an icon added here without a drawing fails `tsc -b`, and the
// guide's icon list is read from the same mirror.
package icons

const (
	Activity       = "activity"
	Alert          = "alert"
	Bug            = "bug"
	Building       = "building"
	Calendar       = "calendar"
	Check          = "check"
	Clock          = "clock"
	Cloud          = "cloud"
	Code           = "code"
	Cpu            = "cpu"
	Database       = "database"
	Dollar         = "dollar"
	File           = "file"
	Flask          = "flask"
	Folder         = "folder"
	Gauge          = "gauge"
	GitBranch      = "git-branch"
	GitCommit      = "git-commit"
	GitMerge       = "git-merge"
	GitPullRequest = "git-pull-request"
	Globe          = "globe"
	Hash           = "hash"
	Info           = "info"
	Layers         = "layers"
	Link           = "link"
	Lock           = "lock"
	Mail           = "mail"
	MapPin         = "map-pin"
	Message        = "message"
	Monitor        = "monitor"
	Package        = "package"
	Phone          = "phone"
	Retry          = "retry"
	Rocket         = "rocket"
	Server         = "server"
	Shield         = "shield"
	Smartphone     = "smartphone"
	Star           = "star"
	Tag            = "tag"
	Terminal       = "terminal"
	Timer          = "timer"
	TrendingDown   = "trending-down"
	TrendingUp     = "trending-up"
	User           = "user"
	Users          = "users"
	X              = "x"
	Zap            = "zap"
)

// All lists every icon, for checks and error messages.
var All = []string{
	Activity,
	Alert,
	Bug,
	Building,
	Calendar,
	Check,
	Clock,
	Cloud,
	Code,
	Cpu,
	Database,
	Dollar,
	File,
	Flask,
	Folder,
	Gauge,
	GitBranch,
	GitCommit,
	GitMerge,
	GitPullRequest,
	Globe,
	Hash,
	Info,
	Layers,
	Link,
	Lock,
	Mail,
	MapPin,
	Message,
	Monitor,
	Package,
	Phone,
	Retry,
	Rocket,
	Server,
	Shield,
	Smartphone,
	Star,
	Tag,
	Terminal,
	Timer,
	TrendingDown,
	TrendingUp,
	User,
	Users,
	X,
	Zap,
}

// Valid reports whether name is one of All.
func Valid(name string) bool {
	for _, k := range All {
		if k == name {
			return true
		}
	}
	return false
}
