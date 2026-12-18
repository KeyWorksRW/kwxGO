package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"unicode"
)

// cmdNew scaffolds a new Go + wxWidgets application.
//
//	kwxgo new myapp
//
// The created project contains main.go, a Windows manifest and resource script,
// go.mod (wired to the installed bundle), optional VS Code tasks, and a README.
func cmdNew(args []string) int {
	fs := flag.NewFlagSet("kwxgo new", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	module := fs.String("module", "", "Go module path (default: the application name)")
	noVSCode := fs.Bool("no-vscode", false, "do not create .vscode tasks/launch files")
	force := fs.Bool("force", false, "write into a non-empty existing directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		return failf("usage: kwxgo new [flags] <name>")
	}
	name := fs.Arg(0)
	if !validName(name) {
		return failf("invalid application name %q: use letters, digits, '-', '_' or '.'", name)
	}
	mod := *module
	if mod == "" {
		mod = name
	}

	dir := name
	if fi, err := os.Stat(dir); err == nil {
		if !fi.IsDir() {
			return failf("%s exists and is not a directory", dir)
		}
		entries, _ := os.ReadDir(dir)
		if len(entries) > 0 && !*force {
			return failf("directory %s already exists and is not empty (use --force to overwrite)", dir)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return failf("%v", err)
	}

	data := templateData{
		Name:      name,
		Title:     strings.ToUpper(name[:1]) + name[1:],
		Module:    mod,
		Year:      "2026",
		HasBundle: false,
	}

	// If a bundle is installed, wire go.mod to it now so the first build has
	// everything it needs.
	tc, tcErr := detectToolchain()
	if tcErr == nil {
		if bdir, err := resolveBundleDir(tc.Lane); err == nil {
			data.HasBundle = true
			data.BundleDir = filepath.ToSlash(bdir)
			data.Lane = tc.Lane.ID
		}
	}

	files := map[string]string{
		"main.go":          tmplMainGo,
		name + ".manifest": tmplManifest,
		name + ".rc":       tmplRC,
		"README.md":        tmplREADME,
		".gitignore":       tmplGitIgnore,
	}
	if !*noVSCode {
		files[".vscode/tasks.json"] = tmplTasksJSON
		files[".vscode/settings.json"] = tmplSettingsJSON
	}
	if data.HasBundle {
		files["go.mod"] = tmplGoMod
	} else {
		files["go.mod"] = tmplGoModNoBundle
	}

	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return failf("%v", err)
		}
		if err := writeTemplate(full, rel, body, data); err != nil {
			return failf("%v", err)
		}
	}

	fmt.Printf("Created %s in %s\n", name, dir)
	if data.HasBundle {
		fmt.Printf("go.mod points github.com/KeyWorksRW/kwxGO at %s\n", data.BundleDir)
	} else {
		fmt.Println("No kwxGO bundle is installed yet. Run \"kwxgo setup\" once, then")
		fmt.Println("run \"kwxgo build\" inside the new directory.")
	}
	fmt.Printf("\nNext:\n  cd %s\n  kwxgo build\n  kwxgo run\n", dir)
	return 0
}

func validName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	for _, r := range name {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

type templateData struct {
	Name      string
	Title     string
	Module    string
	Year      string
	HasBundle bool
	BundleDir string
	Lane      string
}

func writeTemplate(path, name, body string, data templateData) error {
	t, err := template.New(name).Parse(body)
	if err != nil {
		return err
	}
	var sb strings.Builder
	if err := t.Execute(&sb, data); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(sb.String()), 0o644)
}

const tmplMainGo = `// {{.Title}} — a kwxGO application.
package main

import (
	"github.com/KeyWorksRW/kwxGO/wx"
)

func main() {
	wx.Run(func() bool {
		frame := wx.NewFrame(nil, wx.ID_ANY, "{{.Title}}",
			-1, -1, 480, 320, wx.DEFAULT_FRAME_STYLE)

		panel := wx.NewPanel(frame.Ptr(), wx.ID_ANY,
			-1, -1, -1, -1, 0)

		button := wx.NewButton(panel.Ptr(), wx.ID_ANY, "Click Me!",
			50, 50, -1, -1, 0)

		button.Bind(wx.EVT_BUTTON, func(evt *wx.Event) {
			wx.MessageBox("Hello from Go!", "{{.Title}}",
				wx.OK|wx.ICON_INFORMATION, frame.Ptr(), -1, -1)
		})

		frame.Show()
		wx.SetTopWindow(frame.Ptr())
		return true
	})
}
`

const tmplManifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity
    version="1.0.0.0"
    processorArchitecture="*"
    name="{{.Name}}"
    type="win32"
  />
  <description>{{.Title}} (kwxGO)</description>
  <dependency>
    <dependentAssembly>
      <assemblyIdentity
        type="win32"
        name="Microsoft.Windows.Common-Controls"
        version="6.0.0.0"
        processorArchitecture="*"
        publicKeyToken="6595b64144ccf1df"
        language="*"
      />
    </dependentAssembly>
  </dependency>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
      <supportedOS Id="{1f676c76-80e1-4239-95bb-83d0f6d0da78}"/>
      <supportedOS Id="{4a2f28e3-53b9-4441-ba9c-d69d4a4a6e38}"/>
      <supportedOS Id="{35138b9a-5d96-4fbd-8e2d-a2440225f93a}"/>
    </application>
  </compatibility>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness>
    </windowsSettings>
  </application>
</assembly>
`

const tmplRC = `// Resource script for {{.Name}}.exe
// Embeds the application manifest for Windows Common Controls v6.

#include <windows.h>

// Manifest resource
1 RT_MANIFEST "{{.Name}}.manifest"

// Application icon (uncomment and add an .ico file when ready)
// IDI_APPLICATION ICON "icon.ico"

// Version information
VS_VERSION_INFO VERSIONINFO
 FILEVERSION     1,0,0,0
 PRODUCTVERSION  1,0,0,0
 FILEFLAGSMASK   VS_FFI_FILEFLAGSMASK
 FILEFLAGS       0x0L
 FILEOS          VOS_NT_WINDOWS32
 FILETYPE        VFT_APP
 FILESUBTYPE     VFT2_UNKNOWN
BEGIN
    BLOCK "StringFileInfo"
    BEGIN
        BLOCK "040904b0"
        BEGIN
            VALUE "CompanyName",      "{{.Title}}"
            VALUE "FileDescription",  "{{.Title}} Application"
            VALUE "FileVersion",      "1.0.0.0"
            VALUE "InternalName",     "{{.Name}}"
            VALUE "LegalCopyright",   "Copyright (C) {{.Year}}"
            VALUE "OriginalFilename", "{{.Name}}.exe"
            VALUE "ProductName",      "{{.Title}}"
            VALUE "ProductVersion",   "1.0.0.0"
        END
    END
    BLOCK "VarFileInfo"
    BEGIN
        VALUE "Translation", 0x409, 1200
    END
END
`

const tmplGoMod = `module {{.Module}}

go 1.21

require github.com/KeyWorksRW/kwxGO v0.0.0

// Installed by "kwxgo new" for the {{.Lane}} bundle.
replace github.com/KeyWorksRW/kwxGO => {{.BundleDir}}
`

const tmplGoModNoBundle = `module {{.Module}}

go 1.21

require github.com/KeyWorksRW/kwxGO v0.0.0

// Run "kwxgo setup", then "kwxgo build" to point this at the installed bundle.
`

const tmplREADME = `# {{.Title}}

A Go + wxWidgets application built with [kwxGO](https://github.com/KeyWorksRW/kwxGO).

## Build

` + "```sh" + `
kwxgo build        # produces {{.Name}} on Unix, {{.Name}}.exe on Windows
kwxgo run          # build and launch
` + "```" + `

The build uses the prebuilt wxWidgets bundle installed by ` + "`kwxgo setup`" + `.
The resulting executable is self-contained: it links wxWidgets, kwxFFI and the
Go runtime statically and imports only system libraries.

## Layout

| File | Purpose |
| --- | --- |
| ` + "`main.go`" + ` | application entry point using the ` + "`wx`" + ` package |
| ` + "`{{.Name}}.rc`" + ` / ` + "`{{.Name}}.manifest`" + ` | Windows Common Controls v6 + DPI manifest, compiled to ` + "`{{.Name}}_windows.syso`" + ` |
| ` + "`go.mod`" + ` | module definition; replace points at the installed bundle |
`

const tmplGitIgnore = `# Built executables and generated resources
{{.Name}}.exe
{{.Name}}
*.syso
`

const tmplTasksJSON = `{
    // Requires "kwxgo" on PATH (go install github.com/KeyWorksRW/kwxGO/cmd/kwxgo@latest).
    "version": "2.0.0",
    "tasks": [
        {
            "label": "kwxgo build",
            "type": "shell",
            "command": "kwxgo build",
            "group": {
                "kind": "build",
                "isDefault": true
            },
            "problemMatcher": ["$go"]
        },
        {
            "label": "kwxgo build (debug)",
            "type": "shell",
            "command": "kwxgo build --debug",
            "group": "build",
            "problemMatcher": ["$go"]
        }
    ]
}
`

const tmplSettingsJSON = `{
    "go.buildTags": "",
    "files.associations": {
        "*.rc": "rc"
    }
}
`
