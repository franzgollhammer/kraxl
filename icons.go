package main

import (
	"path/filepath"
	"strings"

	"github.com/gdamore/tcell/v3/color"
)

// The colours are the 16 of the terminal palette, so kraxl follows its theme.
const (
	red     = color.XTerm1
	green   = color.XTerm2
	yellow  = color.XTerm3
	blue    = color.XTerm4
	magenta = color.XTerm5
	cyan    = color.XTerm6
	gray    = color.XTerm8
	plain   = color.Default
)

type icon struct {
	glyph string
	color color.Color
}

// Glyphs of Nerd Fonts 3, written as code points because few editors show them.
var (
	iconFolder     = icon{"\uf07b", blue}
	iconFolderOpen = icon{"\uf07c", blue}
	iconFile       = icon{"\uf15b", gray}
	iconLink       = icon{"\uf481", cyan}

	iconText    = icon{"\uf15c", plain}
	iconDoc     = icon{"\ue73e", cyan}
	iconConfig  = icon{"\ue615", gray}
	iconShell   = icon{"\uf489", green}
	iconImage   = icon{"\uf1c5", magenta}
	iconVideo   = icon{"\uf1c8", magenta}
	iconAudio   = icon{"\uf1c7", magenta}
	iconArchive = icon{"\uf1c6", red}
	iconLock    = icon{"\uf023", gray}
	iconKey     = icon{"\uf084", yellow}
	iconData    = icon{"\uf1c0", yellow}
	iconTable   = icon{"\uf0ce", green}
	iconFont    = icon{"\uf031", red}
	iconGit     = icon{"\uf1d3", red}
	iconDocker  = icon{"\uf308", blue}
	iconNode    = icon{"\ue71e", red}
	iconLicense = icon{"\uf24e", yellow}
	iconMake    = icon{"\ue673", yellow}
	iconScript  = icon{"\ue781", yellow}
	iconReact   = icon{"\ue7ba", cyan}
	iconStyle   = icon{"\ue749", blue}
	iconC       = icon{"\ue61e", blue}
	iconCpp     = icon{"\ue61d", blue}
	iconGo      = icon{"\ue627", cyan}
)

var iconByName = map[string]icon{
	".dockerignore":      iconDocker,
	".editorconfig":      iconConfig,
	".env":               iconKey,
	".gitattributes":     iconGit,
	".gitignore":         iconGit,
	".gitmodules":        iconGit,
	".vimrc":             {"\ue62b", green},
	"containerfile":      iconDocker,
	"docker-compose.yml": iconDocker,
	"dockerfile":         iconDocker,
	"go.mod":             iconGo,
	"license":            iconLicense,
	"license.md":         iconLicense,
	"makefile":           iconMake,
	"package-lock.json":  iconLock,
	"package.json":       iconNode,
	"pnpm-lock.yaml":     iconLock,
}

var iconByExt = map[string]icon{
	".7z":      iconArchive,
	".aac":     iconAudio,
	".avif":    iconImage,
	".bash":    iconShell,
	".bmp":     iconImage,
	".c":       iconC,
	".cc":      iconCpp,
	".cjs":     iconScript,
	".conf":    iconConfig,
	".cpp":     iconCpp,
	".css":     iconStyle,
	".csv":     iconTable,
	".db":      iconData,
	".doc":     {"\uf1c2", blue},
	".docx":    {"\uf1c2", blue},
	".ex":      {"\ue62d", magenta},
	".exs":     {"\ue62d", magenta},
	".fish":    iconShell,
	".flac":    iconAudio,
	".gif":     iconImage,
	".go":      iconGo,
	".gz":      iconArchive,
	".h":       iconC,
	".hpp":     iconCpp,
	".htm":     {"\ue736", red},
	".html":    {"\ue736", red},
	".ico":     iconImage,
	".ini":     iconConfig,
	".java":    {"\ue738", red},
	".jpeg":    iconImage,
	".jpg":     iconImage,
	".js":      iconScript,
	".json":    {"\ue60b", yellow},
	".jsonc":   {"\ue60b", yellow},
	".jsx":     iconReact,
	".key":     iconKey,
	".kt":      {"\ue634", magenta},
	".less":    iconStyle,
	".lock":    iconLock,
	".log":     iconText,
	".lua":     {"\ue620", blue},
	".m4a":     iconAudio,
	".md":      iconDoc,
	".mdx":     iconDoc,
	".mjs":     iconScript,
	".mkv":     iconVideo,
	".mov":     iconVideo,
	".mp3":     iconAudio,
	".mp4":     iconVideo,
	".otf":     iconFont,
	".pdf":     {"\uf1c1", red},
	".pem":     iconKey,
	".php":     {"\ue73d", magenta},
	".png":     iconImage,
	".ppt":     {"\uf1c4", red},
	".pptx":    {"\uf1c4", red},
	".py":      {"\ue73c", yellow},
	".rar":     iconArchive,
	".rb":      {"\ue739", red},
	".rs":      {"\ue7a8", red},
	".sass":    {"\ue74b", magenta},
	".scss":    {"\ue74b", magenta},
	".sh":      iconShell,
	".sql":     iconData,
	".sqlite":  iconData,
	".sqlite3": iconData,
	".sum":     iconLock,
	".svelte":  {"\ue697", red},
	".svg":     iconImage,
	".swift":   {"\ue755", red},
	".tar":     iconArchive,
	".tf":      {"\ue8bd", magenta},
	".tgz":     iconArchive,
	".toml":    iconConfig,
	".ts":      {"\ue628", blue},
	".tsv":     iconTable,
	".tsx":     iconReact,
	".ttf":     iconFont,
	".txt":     iconText,
	".vim":     {"\ue62b", green},
	".vue":     {"\ue6a0", green},
	".wav":     iconAudio,
	".webm":    iconVideo,
	".webp":    iconImage,
	".woff":    iconFont,
	".woff2":   iconFont,
	".xls":     iconTable,
	".xlsm":    iconTable,
	".xlsx":    iconTable,
	".xz":      iconArchive,
	".yaml":    iconConfig,
	".yml":     iconConfig,
	".zig":     {"\ue6a9", yellow},
	".zip":     iconArchive,
	".zsh":     iconShell,
	".zst":     iconArchive,
}

func iconFor(n *node) icon {
	if n.dir {
		if n.open {
			return iconFolderOpen
		}
		return iconFolder
	}
	name := strings.ToLower(n.name)
	if found, ok := iconByName[name]; ok {
		return found
	}
	if strings.HasPrefix(name, ".env.") {
		return iconKey
	}
	if found, ok := iconByExt[filepath.Ext(name)]; ok {
		return found
	}
	if n.link != "" {
		return iconLink
	}
	if n.executable() {
		return iconShell
	}
	return iconFile
}
