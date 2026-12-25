// Package gui implements Brawlhaus's native desktop interface on Fyne.
// Layout-first: every control delegates to the tested launcher core.
package gui

import _ "embed"

import (
	"image/color"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"brawlhaus/internal/launcher"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

//go:embed assets/icon.png
var iconPNG []byte

// Run starts the desktop interface against a launcher instance.
func Run(l App, version string) {
	shortVer := strings.TrimPrefix(version, "brawlhaus ")
	a := app.NewWithID("gg.brawlhaus")
	a.Settings().SetTheme(bblTheme{})
	a.SetIcon(fyne.NewStaticResource("icon.png", iconPNG))
	w := a.NewWindow("Brawlhaus " + shortVer)
	w.Resize(fyne.NewSize(820, 860))
	w.CenterOnScreen()

	heading := func(s string) *widget.Label {
		lbl := widget.NewLabel(strings.ToUpper(s))
		lbl.TextStyle = fyne.TextStyle{Bold: true}
		lbl.SizeName = theme.SizeNameSubHeadingText
		return lbl
	}
	subtle := func(s string) *widget.Label {
		lbl := widget.NewLabel(s)
		lbl.SizeName = theme.SizeNameCaptionText
		lbl.Wrapping = fyne.TextWrapWord
		return lbl
	}
	caption := func(s string) *widget.Label {
		lbl := widget.NewLabel(s)
		lbl.SizeName = theme.SizeNameCaptionText
		return lbl
	}
	card := func(children ...fyne.CanvasObject) fyne.CanvasObject {
		bg := canvas.NewRectangle(colSurface)
		bg.CornerRadius = 12
		bg.StrokeColor = colSurfaceBorder
		bg.StrokeWidth = 1
		return container.NewStack(bg, container.NewPadded(container.NewVBox(children...)))
	}
	minWidth := func(w float32, obj fyne.CanvasObject) fyne.CanvasObject {
		r := canvas.NewRectangle(color.Transparent)
		r.SetMinSize(fyne.NewSize(w, 1))
		return container.NewStack(r, obj)
	}
	gap := func(h float32) fyne.CanvasObject {
		r := canvas.NewRectangle(color.Transparent)
		r.SetMinSize(fyne.NewSize(1, h))
		return r
	}

	var tabsRef *container.AppTabs
	var refresh func() // assigned below; buttons may call it
	var haveCfg bool   // flips true after the first config fill; false forces a reload
	setupExpanded := os.Getenv("BBL_SETUP_EXPANDED") == "1"

	checkRow := func(c launcher.ConfigCheck) fyne.CanvasObject {
		mark := canvas.NewText("✓", colGood)
		info := c.Label
		if !c.OK {
			mark = canvas.NewText("✗", colBad)
			if c.Detail != "" {
				info += " — " + c.Detail
			}
		}
		mark.TextSize = 15
		mark.TextStyle = fyne.TextStyle{Bold: true}
		return container.NewHBox(mark, subtle(info))
	}

	// ---------- Play tab ------------------------------------------------------
	gameSel := widget.NewSelect([]string{}, nil)
	gameSelOnChanged = func(key string) {
		if key == "" || key == l.ActiveGameKey() {
			return
		}
		go func() {
			cfg := l.Config()
			if cfg.Presets[key] == nil {
				return
			}
			cfg.ActivePreset = key
			if err := l.SaveConfig(cfg); err != nil {
				toast(w, "switch preset: "+err.Error())
				return
			}
			fyne.Do(func() { haveCfg = false }) // reload the per-preset fields
		}()
	}
	gameSel.OnChanged = gameSelOnChanged
	codeEntry := widget.NewEntry()
	codeEntry.SetPlaceHolder("paste a bbl1-… join code")

	joinCode := widget.NewEntry()
	joinCode.SetPlaceHolder("(no room open)")
	var currentCode string
	joinCode.OnChanged = func(s string) {
		if s != currentCode {
			joinCode.SetText(currentCode)
		}
	}
	setCode := func(code string) {
		currentCode = code
		joinCode.SetText(code)
	}

	logView := widget.NewLabel("—")
	logView.TextStyle = fyne.TextStyle{Monospace: true}
	logView.Wrapping = fyne.TextWrapBreak
	logView.SizeName = theme.SizeNameCaptionText
	logBg := canvas.NewRectangle(color.NRGBA{R: 0x0e, G: 0x0f, B: 0x17, A: 0xff})
	logBg.CornerRadius = 8
	logScroll := container.NewVScroll(logView)
	logScroll.SetMinSize(fyne.NewSize(0, 170))
	logCard := container.NewStack(logBg, container.NewPadded(logScroll))
	var lastTail string
	btnCopyLog := widget.NewButtonWithIcon("Copy log", theme.ContentCopyIcon(), func() {
		if lastTail == "" {
			toast(w, "no log to copy")
			return
		}
		w.Clipboard().SetContent(lastTail)
		toast(w, "Dolphin log copied")
	})
	btnCopyLog.Importance = widget.LowImportance
	logItem := widget.NewAccordionItem("Dolphin log", container.NewVBox(
		container.NewHBox(layout.NewSpacer(), btnCopyLog),
		logCard,
	))
	logAccordion := widget.NewAccordion(logItem)

	// status pill: rounded colored chip + colored text, both mutable
	pillBg := canvas.NewRectangle(colIdle)
	pillBg.CornerRadius = 12
	pillText := canvas.NewText("idle", color.NRGBA{R: 0xf2, G: 0xf4, B: 0xff, A: 0xff})
	pillText.TextSize = 12.5
	pillText.TextStyle = fyne.TextStyle{Bold: true}
	pill := container.NewStack(pillBg, container.NewCenter(container.NewPadded(pillText)))
	pillWrap := container.NewHBox(pill, layout.NewSpacer())

	detail := subtle("")

	btnHost := widget.NewButtonWithIcon("Host a room", theme.MediaPlayIcon(), nil)
	btnHost.Importance = widget.HighImportance
	btnCopy := widget.NewButtonWithIcon("Copy code", theme.ContentCopyIcon(), nil)
	btnJoin := widget.NewButton("Join", nil)
	btnLaunch := widget.NewButtonWithIcon("Launch Dolphin", theme.MediaPlayIcon(), nil)
	btnLaunch.Importance = widget.HighImportance
	btnCancel := widget.NewButton("Reset", nil)
	seatsSel := widget.NewSelect([]string{"2 players", "3 players", "4 players"}, nil)
	seatsSel.OnChanged = func(label string) {
		if len(label) == 0 {
			return
		}
		n := int(label[0] - '0')
		if n < 2 || n > 4 {
			return
		}
		go func() {
			cfg := l.Config()
			if cfg.RoomSize == n {
				return
			}
			cfg.RoomSize = n
			if err := l.SaveConfig(cfg); err != nil {
				toast(w, "room seats: "+err.Error())
			}
		}()
	}
	btnLaunchOffline := widget.NewButton("Launch offline", nil)
	btnLaunchOffline.OnTapped = func() {
		go func() {
			if err := l.LaunchOffline(); err != nil {
				toast(w, explainError(err.Error()))
				return
			}
			toast(w, "Dolphin is starting in offline mode…")
		}()
	}

	btnHost.OnTapped = func() {
		go func() {
			code, err := l.Host()
			fyne.Do(func() {
				if err != nil {
					toast(w, explainError(err.Error()))
				} else {
					setCode(code)
					toast(w, "room open — share the join code")
				}
				refreshGames(gameSel, l)
			})
		}()
	}
	btnCopy.OnTapped = func() {
		if joinCode.Text != "" {
			w.Clipboard().SetContent(joinCode.Text)
			toast(w, "join code copied")
		}
	}
	btnJoin.OnTapped = func() {
		code := strings.TrimSpace(codeEntry.Text)
		go func() {
			err := l.Join(code)
			fyne.Do(func() {
				if err != nil {
					toast(w, explainError(err.Error()))
					return
				}
				toast(w, "joined — waiting for the host to launch")
			})
		}()
	}
	btnLaunch.OnTapped = func() {
		go func() {
			_, err := l.Launch()
			fyne.Do(func() {
				if err != nil {
					toast(w, explainError(err.Error()))
					return
				}
				toast(w, "Dolphin is spawning…")
			})
		}()
	}
	btnCancel.OnTapped = func() {
		fyne.Do(func() {
			_ = l.Cancel()
			_ = l.Reset()
			setCode("")
			toast(w, "session cleared")
		})
	}

	setupRows := container.NewVBox()
	setupCard := card(
		heading("Setup"),
		setupRows,
	)
	openSettingsBtn := widget.NewButton("Open Settings", func() {
		tabsRef.SelectIndex(2)
	})
	openSettingsBtn.Importance = widget.LowImportance
	btnSetupShow := widget.NewButton("Details", func() {
		fyne.Do(func() {
			setupExpanded = true
			refresh()
		})
	})
	btnSetupShow.Importance = widget.LowImportance
	btnSetupHide := widget.NewButton("Hide", func() {
		fyne.Do(func() {
			setupExpanded = false
			refresh()
		})
	})
	btnSetupHide.Importance = widget.LowImportance
	setupCompleteMark := canvas.NewText("✓", colGood)
	setupCompleteMark.TextSize = 15
	setupCompleteMark.TextStyle = fyne.TextStyle{Bold: true}
	setupCompleteLabel := widget.NewLabel("Setup complete")
	setupCompactRow := container.NewBorder(nil, nil,
		container.NewHBox(setupCompleteMark, setupCompleteLabel),
		btnSetupShow)

	matchTab := container.NewVBox(
		setupCard,
		gap(10),
		card(
			heading("Game"),
			container.NewGridWithColumns(2, subtle("preset"), container.New(layout.NewGridWrapLayout(fyne.NewSize(300, 36)), gameSel)),
		),
		gap(10),
		card(
			heading("Host"),
			container.NewGridWithColumns(2, btnHost, btnCopy),
			container.NewGridWithColumns(2, subtle("Players"), container.New(layout.NewGridWrapLayout(fyne.NewSize(300, 36)), seatsSel)),
			subtle("Join code — share it with the players"),
			joinCode,
		),
		gap(10),
		card(
			heading("Join someone's room"),
			container.NewBorder(nil, nil, nil, btnJoin, codeEntry),
		),
		gap(10),
		card(
			heading("Session"),
			pillWrap,
			detail,
			gap(2),
			container.NewGridWithColumns(3, btnLaunch, btnLaunchOffline, btnCancel),
		),
		gap(10),
		logAccordion,
	)

	// ---------- Rendezvous tab -------------------------------------------------
	btnRV := widget.NewButton("Start rendezvous", nil)
	rvState := widget.NewLabel("stopped")
	rvState.TextStyle = fyne.TextStyle{Bold: true}
	rvDetail := subtle("Server stopped.")
	lanInfo := subtle("")

	btnRV.OnTapped = func() {
		fyne.Do(func() {
			if strings.HasPrefix(rvState.Text, "running") {
				st := l.StopRendezvous(false)
				if st.Running {
					rvState.SetText("running (external)")
					rvDetail.SetText(st.Detail)
				} else {
					rvState.SetText("stopped")
					btnRV.SetText("Start rendezvous")
					rvDetail.SetText("Server stopped.")
				}
				return
			}
			st := l.StartRendezvous()
			if st.Running {
				rvState.SetText("running on :" + st.Port)
				btnRV.SetText("Stop rendezvous")
				rvDetail.SetText("Server is up and listening on port " + st.Port + ". Your friend can now reach it through your join code.")
			} else {
				rvState.SetText("stopped")
				rvDetail.SetText(st.Detail)
			}
		})
	}
	btnCleanup := widget.NewButtonWithIcon("Stop stray instances", theme.CancelIcon(), func() {
		fyne.Do(func() {
			killed := l.CleanupInstances()
			if len(killed) == 0 {
				toast(w, "no stray instances found")
			} else {
				toast(w, "closed "+itoa(len(killed))+" stray instance(s)")
			}
		})
	})

	step := func(n string, s string) fyne.CanvasObject {
		num := widget.NewLabel(n)
		num.TextStyle = fyne.TextStyle{Bold: true}
		return container.NewBorder(nil, nil, container.New(layout.NewGridWrapLayout(fyne.NewSize(26, 24)), num), nil, subtle(s))
	}

	rvTab := container.NewVBox(
		card(
			heading("Rendezvous server"),
			subtle("This is the meeting point that helps you and your friend find each other — after that the game connects your two computers directly. Only the person hosting the room needs to run it; if you are joining a friend, you can skip this tab entirely."),
			container.NewBorder(nil, nil, nil, btnRV, rvState),
			rvDetail,
			lanInfo,
		),
		gap(10),
		card(
			heading("How to host a game"),
			step("1.", "Press \u201cStart rendezvous\u201d. If your computer asks whether to allow it through the firewall, choose Allow."),
			step("2.", "Let visitors through your router: open your router\u2019s settings page in a web browser and add a port-forwarding rule that sends port 7331 (both TCP and UDP) to this computer\u2019s local address shown above."),
			step("3.", "Open the Match tab and press \u201cHost a room\u201d."),
			step("4.", "Send the join code to the other players. Once everyone has joined, press \u201cLaunch Dolphin\u201d — the game opens on every computer."),
		),
		gap(10),
		card(
			heading("Joining a friend\u2019s game?"),
			subtle("Nothing to do here. Paste the code your friend sent you into the Match tab and press Join — everything else is automatic."),
		),
	)

	// ---------- Settings tab ---------------------------------------------------
	nameEntry := widget.NewEntry()
	secServer := newSecretField("the address friends reach you at")
	secPubIP := newSecretField("auto-detected — only set to override")
	dolphinEntry := widget.NewEntry()
	userDirEntry := widget.NewEntry()
	gameEntry := widget.NewEntry()
	sdEntry := widget.NewEntry()
	baseEntry := widget.NewEntry()
	geckoEntry := widget.NewEntry()
	frameEntry := widget.NewEntry()
	frameEntry.SetPlaceHolder("0–5, blank = default")
	delaySel := widget.NewSelect([]string{"safe", "normal", "aggressive"}, nil)
	backendSel := widget.NewSelect([]string{"Vulkan", "OpenGL", "Direct3D 11", "Direct3D 12"}, nil)
	resSel := widget.NewSelect([]string{"1", "2", "3", "4", "5", "6"}, nil)

	pickPath := func(folderMode bool, title, start string, cb func(string)) {
		if start != "" && !isDir(start) {
			start = parentDir(start)
		}
		go func() {
			if p, handled := pickNativePath(folderMode, title, start); handled {
				if p != "" {
					fyne.Do(func() { cb(p) })
				}
				return
			}
			fyne.Do(func() {
				if folderMode {
					dialog.NewFolderOpen(func(ur fyne.ListableURI, err error) {
						if err == nil && ur != nil {
							cb(ur.Path())
						}
					}, w).Show()
					return
				}
				dialog.ShowFileOpen(func(ur fyne.URIReadCloser, err error) {
					if err != nil || ur == nil {
						return
					}
					p := ur.URI().Path()
					ur.Close()
					cb(p)
				}, w)
			})
		}()
	}

	browseFile := func(target *widget.Entry, dirToo bool) *widget.Button {
		btn := widget.NewButton("Browse…", nil)
		btn.OnTapped = func() {
			title := "Choose a file"
			if dirToo {
				title = "Choose a folder"
			}
			pickPath(dirToo, title, strings.TrimSpace(target.Text), func(p string) {
				target.SetText(p)
			})
		}
		return btn
	}

	showISOHelp := func() {
		mono := func(s string) *widget.Label {
			lbl := widget.NewLabel(s)
			lbl.TextStyle = fyne.TextStyle{Monospace: true}
			lbl.SizeName = theme.SizeNameCaptionText
			lbl.Wrapping = fyne.TextWrapBreak
			return lbl
		}
		body := container.NewVBox(
			subtle("Needs a clean, unmodified Super Smash Bros. Brawl disc image. Any region works (USA, Europe, Japan, Korea) — the game is identified by its disc header (for example RSBE01 for USA), not the filename."),
			gap(6),
			subtle("Known-good USA Rev 2 reference (what you get from a clean dump):"),
			mono("size    8,511,160,320 bytes (7.9 GiB)"),
			mono("md5     52ce7160ced2505ad5e397477d0ea4fe"),
			mono("sha256  8c5973f26f7d9eb716cd79e92a2dd9c01d3bdcf4fdf4d38d006c133112feb7cf"),
			gap(6),
			subtle("Compressed .rvz / .wbfs copies work too (matched by filename)."),
		)
		dialog.NewCustom("Brawl base ISO", "Close", minWidth(620, body), w).Show()
	}
	btnISOHelp := widget.NewButtonWithIcon("", theme.HelpIcon(), showISOHelp)
	btnISOHelp.Importance = widget.LowImportance

	showSDHelp := func() {
		var link fyne.CanvasObject = widget.NewLabel("https://github.com/Project-Plus-Development-Team/PPlusReleases/releases")
		if u, uerr := url.Parse("https://github.com/Project-Plus-Development-Team/PPlusReleases/releases"); uerr == nil {
			link = widget.NewHyperlink("Project+ releases — get the SD image", u)
		}
		body := container.NewVBox(
			subtle("The SD image is the virtual SD card the game loads its mod data from. For Project+ that is the netplay-ready sd.raw (about 2 GB)."),
			gap(6),
			subtle("Don't have it yet? Download it from the official releases page:"),
			link,
			gap(6),
			subtle("Point this field at your .raw file — usually inside your Brawlback Client folder (for example SDs/sd.raw)."),
			subtle("Detect my setup looks for a file named sd.raw automatically."),
		)
		dialog.NewCustom("SD image", "Close", minWidth(540, body), w).Show()
	}
	btnSDHelp := widget.NewButtonWithIcon("", theme.HelpIcon(), showSDHelp)
	btnSDHelp.Importance = widget.LowImportance

	btnSave := widget.NewButtonWithIcon("Save settings", theme.DocumentSaveIcon(), func() {
		fyne.Do(func() {
			cfg := l.Config()
			cfg.PlayerName = nameEntry.Text
			cfg.RendezvousServer = strings.TrimSpace(secServer.Value())
			cfg.PublicIP = strings.TrimSpace(secPubIP.Value())
			cfg.DolphinPath = dolphinEntry.Text
			cfg.DolphinUserDir = userDirEntry.Text
			cfg.InputDelayMode = orDefault(delaySel.Selected, "normal")
			cfg.Backend = launcher.NormalizeBackend(backendSel.Selected)
			if n := atoiOr(resSel.Selected, 1); n > 0 {
				cfg.InternalResolution = n
			}
			if key := cfg.ActivePreset; cfg.Presets[key] != nil {
				p := cfg.Presets[key]
				p.GamePath = strings.TrimSpace(gameEntry.Text)
				p.SDPath = sdEntry.Text
				p.BrawlISOPath = baseEntry.Text
				p.GeckoCodesPath = geckoEntry.Text
				if f := strings.TrimSpace(frameEntry.Text); f == "" {
					p.FrameBoundary = nil
				} else if n := atoiOr(f, 5); n <= 5 {
					p.FrameBoundary = &n
				}
			}
			if err := l.SaveConfig(cfg); err != nil {
				toast(w, "save: "+err.Error())
				return
			}
			toast(w, "settings saved")
			refreshGames(gameSel, l)
		})
	})
	btnSave.Importance = widget.HighImportance

	btnDolphinSettings := widget.NewButtonWithIcon("Configure Dolphin…", theme.SettingsIcon(), func() {
		go func() {
			direct, err := l.OpenDolphinConfig(false)
			if err != nil {
				toast(w, "Dolphin settings: "+err.Error())
				return
			}
			if direct {
				toast(w, "Dolphin settings window opened")
			} else {
				toast(w, "Dolphin opened — choose Options → Configuration in its menu bar")
			}
		}()
	})
	btnDolphinControllers := widget.NewButtonWithIcon("Controller settings…", theme.SettingsIcon(), func() {
		go func() {
			if _, err := l.OpenDolphinConfig(true); err != nil {
				toast(w, "Dolphin controller settings: "+err.Error())
				return
			}
			toast(w, "Dolphin controller settings opened")
		}()
	})

	fieldRow := func(label string, entry fyne.CanvasObject, btn *widget.Button) *fyne.Container {
		left := container.New(layout.NewGridWrapLayout(fyne.NewSize(170, 36)), widget.NewLabel(label))
		if btn != nil {
			return container.NewBorder(nil, nil, left, btn, entry)
		}
		return container.NewBorder(nil, nil, left, nil, entry)
	}

	fillDetected := func(d launcher.DetectedSetup, onlyEmpty bool) []string {
		var filled []string
		set := func(entry *widget.Entry, v, label string) {
			if v == "" {
				return
			}
			cur := strings.TrimSpace(entry.Text)
			// Fill empty fields, and repair stale ones (path no longer exists)
			// — but never overwrite a hand-set path that is still valid.
			if onlyEmpty && cur != "" && pathExists(cur) {
				return
			}
			entry.SetText(v)
			filled = append(filled, label)
		}
		set(dolphinEntry, d.DolphinPath, "Dolphin executable")
		set(userDirEntry, d.DolphinUserDir, "Dolphin user folder")
		set(gameEntry, d.GamePath, "Game launcher")
		set(sdEntry, d.SDPath, "SD image")
		set(baseEntry, d.BrawlISOPath, "Brawl base ISO")
		set(geckoEntry, d.GeckoCodesPath, "Gecko codes")
		return filled
	}
	runDetectWith := func(run func() launcher.DetectedSetup, where string, onlyEmpty bool) {
		d := run()
		fyne.Do(func() {
			filled := fillDetected(d, onlyEmpty)
			prefix := ""
			if where != "" {
				prefix = "In " + parentDir(where) + "/" + filepath.Base(where) + ": "
			}
			msg := ""
			if len(filled) > 0 {
				msg = prefix + "found and filled: " + strings.Join(filled, ", ") + ". Review, then press Save settings."
			} else if len(d.Notes) > 0 {
				msg = prefix + "nothing new to fill.\n\n" + strings.Join(d.Notes, "\n")
			} else {
				msg = "Everything already set — nothing to change."
			}
			toast(w, msg)
		})
	}
	btnDetectFolder := widget.NewButtonWithIcon("Detect in folder…", theme.FolderIcon(), func() {
		pickPath(true, "Choose the folder with your Brawlback Client", "", func(root string) {
			go runDetectWith(func() launcher.DetectedSetup { return l.AutoDetectIn(root) }, root, true)
		})
	})
	btnDetectFolder.Importance = widget.HighImportance

	settingsTab := container.NewVBox(
		card(
			heading("Quick setup"),
			subtle("Pick the folder where your Brawlback Client lives (or wherever your game files are) — it looks only inside that folder and fills any empty or stale paths below."),
			container.NewHBox(btnDetectFolder, layout.NewSpacer()),
		),
		gap(10),
		card(
			heading("Identity & network"),
			fieldRow("Player name", nameEntry, nil),
			fieldRow("Rendezvous address", secServer.entry, secServer.btn),
			subtle("The address friends reach you at (your WAN IP or a DDNS name). It goes into your join codes and your own server."),
			fieldRow("Public IP (advanced)", secPubIP.entry, secPubIP.btn),
			subtle("Only used when the server runs behind your router: rewrites LAN punch addresses to your public IP. Leave blank to auto-detect."),
		),
		gap(10),
		card(
			heading("Dolphin"),
			fieldRow("Dolphin executable", dolphinEntry, browseFile(dolphinEntry, false)),
			fieldRow("Dolphin user folder", userDirEntry, browseFile(userDirEntry, true)),
			container.NewGridWithColumns(2, btnDolphinSettings, btnDolphinControllers),
			subtle("Opens Dolphin's own settings using the paths above — video, audio, and graphics options live there. Controller mapping is its own panel."),
		),
		gap(10),
		card(
			heading("Active game assets"),
			fieldRow("Game launcher (.dol)", gameEntry, browseFile(gameEntry, false)),
			container.NewBorder(nil, nil,
				container.New(layout.NewGridWrapLayout(fyne.NewSize(170, 36)),
					container.NewHBox(widget.NewLabel("SD image"), btnSDHelp)),
				browseFile(sdEntry, false), sdEntry),
			container.NewBorder(nil, nil,
				container.New(layout.NewGridWrapLayout(fyne.NewSize(170, 36)),
					container.NewHBox(widget.NewLabel("Brawl base ISO"), btnISOHelp)),
				browseFile(baseEntry, false), baseEntry),
			fieldRow("Gecko codes ini", geckoEntry, browseFile(geckoEntry, false)),
			fieldRow("Frame boundary", frameEntry, nil),
		),
		gap(10),
		card(
			heading("Session defaults"),
			container.NewGridWithColumns(3,
				container.NewVBox(subtle("input delay"), delaySel),
				container.NewVBox(subtle("video backend"), backendSel),
				container.NewVBox(subtle("internal resolution"), resSel),
			),
		),
		gap(10),
		btnSave,
	)

	// ---------- Debug tab ------------------------------------------------------
	debugBanner := canvas.NewText("DEBUG", colBad)
	debugBanner.TextSize = 20
	debugBanner.TextStyle = fyne.TextStyle{Bold: true}
	debugNote := subtle("Tidying helpers and log locations. Nothing on this tab touches your settings or saves.")

	btnLogsDolphin := widget.NewButtonWithIcon("Open Dolphin logs folder", theme.FolderOpenIcon(), func() {
		go func() {
			if err := l.OpenLogsFolder("dolphin"); err != nil {
				toast(w, "Dolphin logs: "+err.Error())
			}
		}()
	})
	btnLogsRuntime := widget.NewButtonWithIcon("Open launcher logs folder", theme.FolderOpenIcon(), func() {
		go func() {
			if err := l.OpenLogsFolder("runtime"); err != nil {
				toast(w, "launcher logs: "+err.Error())
			}
		}()
	})

	debugTab := container.NewVBox(
		card(
			container.NewHBox(debugBanner, layout.NewSpacer()),
			debugNote,
		),
		gap(10),
		card(
			heading("Tidying up"),
			container.NewHBox(btnCleanup, layout.NewSpacer()),
			subtle("Closes leftover launcher copies and Dolphin windows from earlier attempts. Your settings and saves are never touched."),
		),
		gap(10),
		card(
			heading("Logs"),
			container.NewGridWithColumns(2, btnLogsDolphin, btnLogsRuntime),
			subtle("Dolphin logs folder: where dolphin.log lives (netplay sync detail). Launcher logs folder: rendezvous.log, per-match status files and helper output."),
		),
	)

	debugIcon := fyne.NewStaticResource("debug.svg", []byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#e05252" d="M12 2 L23 21 L1 21 Z"/><rect x="11" y="9.5" width="2" height="6" fill="#0a0c0b"/><rect x="11" y="16.5" width="2" height="2.2" fill="#0a0c0b"/></svg>`))

	tabs := container.NewAppTabs(
		container.NewTabItem("Play", container.NewVScroll(container.NewPadded(matchTab))),
		container.NewTabItem("Rendezvous", container.NewVScroll(container.NewPadded(rvTab))),
		container.NewTabItem("Settings", container.NewVScroll(container.NewPadded(settingsTab))),
		container.NewTabItemWithIcon("Debug", debugIcon, container.NewVScroll(container.NewPadded(debugTab))),
	)
	tabsRef = tabs

	// ---------- footer ---------------------------------------------------------
	footerVer := caption("Brawlhaus " + shortVer)
	footerRV := caption("rendezvous: stopped")
	footer := container.NewBorder(widget.NewSeparator(), nil, footerVer, footerRV)
	switch os.Getenv("BBL_START_TAB") {
	case "rendezvous":
		tabs.SelectIndex(1)
	case "settings":
		tabs.SelectIndex(2)
	case "debug":
		tabs.SelectIndex(3)
	}
	w.SetContent(container.NewBorder(nil, footer, nil, nil, tabs))

	// ---------- initial fill + polling ----------------------------------------
	setPill := func(state string, c color.NRGBA) {
		pillText.Text = state
		// dark text on light accents (mint), light text on dark chips
		if int(c.R)+int(c.G)+int(c.B) > 380 {
			pillText.Color = color.NRGBA{R: 0x06, G: 0x13, B: 0x0d, A: 0xff}
		} else {
			pillText.Color = color.NRGBA{R: 0xe6, G: 0xef, B: 0xe9, A: 0xff}
		}
		pillText.Refresh()
		pillBg.FillColor = c
		pillBg.Refresh()
	}

	refresh = func() {
		fyne.Do(func() {
			if !haveCfg {
				c := l.Config()
				nameEntry.SetText(c.PlayerName)
				secServer.Set(c.RendezvousServer)
				secPubIP.Set(c.PublicIP)
				dolphinEntry.SetText(c.DolphinPath)
				userDirEntry.SetText(c.DolphinUserDir)
				delaySel.Selected = c.InputDelayMode
				delaySel.Refresh()
				backendSel.Selected = backendLabelFor(c.Backend)
				backendSel.Refresh()
				seatsSel.Selected = seatLabelFor(c.RoomSize)
				seatsSel.Refresh()
				resSel.Selected = itoa(c.InternalResolution)
				resSel.Refresh()
				if p := c.Presets[c.ActivePreset]; p != nil {
					gameEntry.SetText(p.GamePath)
					sdEntry.SetText(p.SDPath)
					baseEntry.SetText(p.BrawlISOPath)
					geckoEntry.SetText(p.GeckoCodesPath)
					if p.FrameBoundary != nil {
						frameEntry.SetText(itoa(*p.FrameBoundary))
					}
				}
				haveCfg = true
				refreshGames(gameSel, l)
			}
			checks := l.SettingsHealth()
			allOK := true
			for _, c := range checks {
				if !c.OK {
					allOK = false
				}
			}
			if allOK && !setupExpanded {
				setupRows.Objects = []fyne.CanvasObject{setupCompactRow}
			} else {
				var rows []fyne.CanvasObject
				for _, c := range checks {
					rows = append(rows, checkRow(c))
				}
				if allOK {
					rows = append(rows, container.NewBorder(nil, nil, nil, btnSetupHide))
				} else {
					rows = append(rows, container.NewHBox(openSettingsBtn, layout.NewSpacer()))
					rows = append(rows, subtle("Hosting and launching stay disabled until every item is ✓. In Settings you can pick the folder where your Brawlback Client lives and let it fill these in."))
				}
				setupRows.Objects = rows
			}
			setupRows.Refresh()
			for _, b := range []*widget.Button{btnHost, btnLaunch, btnLaunchOffline} {
				if allOK {
					b.Enable()
				} else {
					b.Disable()
				}
			}
			v := l.View()
			state, col, det := phaseInfo(v)
			det = withParityWarning(v, det)
			setPill(state, col)
			detail.SetText(det)
			if v.JoinCode != "" && currentCode != v.JoinCode {
				setCode(v.JoinCode)
			}
			lastTail = v.DolphinLogTail
			logView.SetText(lastLines(v.DolphinLogTail, 12))
			if st := l.RendezvousStatusView(); st.Running {
				rvState.SetText("running on :" + st.Port)
				btnRV.SetText("Stop rendezvous")
				lanInfo.SetText("This computer's local address: " + orDash(st.LANIP))
				footerRV.SetText("rendezvous: running on :" + st.Port)
			} else {
				rvState.SetText("stopped")
				btnRV.SetText("Start rendezvous")
				lanInfo.SetText("This computer's local address: " + orDash(st.LANIP))
				footerRV.SetText("rendezvous: stopped")
			}
		})
	}
	refresh()
	go func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for range t.C {
			// Roster refresh is network I/O: keep it off the UI thread.
			_ = l.Refresh()
			refresh()
		}
	}()

	// ---------- first-run onboarding -------------------------------------------
	failingLabels := func(checks []launcher.ConfigCheck) []string {
		var out []string
		for _, c := range checks {
			if !c.OK {
				out = append(out, c.Label)
			}
		}
		return out
	}
	showOnboarding := func() {
		checksBox := container.NewVBox()
		var dlg *dialog.CustomDialog
		note := subtle("")
		btnFinish := widget.NewButtonWithIcon("Start using Brawlhaus", theme.ConfirmIcon(), func() {
			l.MarkOnboardingDone()
			dlg.Hide()
		})
		btnFinish.Importance = widget.HighImportance
		rebuild := func() bool {
			all := true
			var rows []fyne.CanvasObject
			for _, c := range l.SettingsHealth() {
				if !c.OK {
					all = false
				}
				rows = append(rows, checkRow(c))
			}
			checksBox.Objects = rows
			checksBox.Refresh()
			if all {
				btnFinish.Enable()
			} else {
				btnFinish.Disable()
			}
			return all
		}
		btnChoose := widget.NewButtonWithIcon("Choose Brawlback folder…", theme.FolderIcon(), func() {
			pickPath(true, "Choose your Brawlback Client folder", "", func(root string) {
				go func() {
					d := l.AutoDetectIn(root)
					cfg := l.Config()
					var filled []string
					set := func(dst *string, v, label string) {
						if v == "" {
							return
						}
						cur := strings.TrimSpace(*dst)
						if cur != "" && pathExists(cur) {
							return
						}
						*dst = v
						filled = append(filled, label)
					}
					set(&cfg.DolphinPath, d.DolphinPath, "Dolphin executable")
					set(&cfg.DolphinUserDir, d.DolphinUserDir, "Dolphin user folder")
					if p := cfg.Presets[cfg.ActivePreset]; p != nil {
						set(&p.GamePath, d.GamePath, "Game launcher")
						set(&p.SDPath, d.SDPath, "SD image")
						set(&p.BrawlISOPath, d.BrawlISOPath, "Brawl base ISO")
						set(&p.GeckoCodesPath, d.GeckoCodesPath, "Gecko codes ini")
					}
					var saveErr error
					if len(filled) > 0 {
						saveErr = l.SaveConfig(cfg)
					}
					fyne.Do(func() {
						haveCfg = false // reload the Settings tab fields
						all := rebuild()
						msg := ""
						switch {
						case saveErr != nil:
							msg = "couldn't save: " + saveErr.Error()
						case len(filled) > 0 && all:
							msg = "All set — found: " + strings.Join(filled, ", ") + ". Press the button below to finish."
						case len(filled) > 0:
							msg = "Found: " + strings.Join(filled, ", ") + ". Still missing: " + strings.Join(failingLabels(l.SettingsHealth()), ", ") + "."
						default:
							msg = "Nothing found in that folder. " + strings.Join(d.Notes, " ")
						}
						note.SetText(msg)
					})
				}()
			})
		})
		btnChoose.Importance = widget.HighImportance
		btnSkip := widget.NewButton("Skip — I'll configure it manually", func() {
			l.MarkOnboardingDone()
			dlg.Hide()
		})
		body := container.NewVBox(
			subtle("Brawlhaus needs five things before you can play: the Brawlback-Dolphin executable from your Brawlback Client, its user folder, your game's SD image, the Super Smash Bros. Brawl ISO, and the Gecko codes file."),
			gap(6),
			subtle("If you have the Brawlback Client installed, choose its folder and these are found automatically. You can also set everything by hand in Settings."),
			gap(6),
			checksBox,
			note,
			gap(6),
			container.NewHBox(btnChoose, layout.NewSpacer(), btnFinish, btnSkip),
		)
		dlg = dialog.NewCustomWithoutButtons("Welcome to Brawlhaus "+shortVer, minWidth(640, body), w)
		rebuild()
		dlg.Show()
	}
	switch os.Getenv("BBL_SHOW_HELP") {
	case "iso":
		time.AfterFunc(1500*time.Millisecond, func() { fyne.Do(showISOHelp) })
	case "sd":
		time.AfterFunc(1500*time.Millisecond, func() { fyne.Do(showSDHelp) })
	}
	{
		allOK := true
		for _, c := range l.SettingsHealth() {
			if !c.OK {
				allOK = false
			}
		}
		if !allOK && !l.OnboardingDone() {
			time.AfterFunc(1200*time.Millisecond, func() { fyne.Do(showOnboarding) })
		}
	}
	w.ShowAndRun()
}

// phaseInfo maps a MatchView to the pill's short state, its color, and a
// human detail sentence.
func phaseInfo(v launcher.MatchView) (string, color.NRGBA, string) {
	state := strings.ToLower(string(v.Phase))
	det := ""
	if v.Role != "" {
		det = "role: " + v.Role
		if v.Seat > 0 {
			det += " · seat " + itoa(v.Seat)
		}
	}
	if v.PlayerCount > 0 && v.Phase == launcher.PhaseLobby {
		det += " · players " + itoa(len(v.Players)) + "/" + itoa(v.PlayerCount)
	}
	if v.LaunchBlocker != "" {
		det = strings.TrimSpace(det + " — " + v.LaunchBlocker)
	}
	last := ""
	if lines := splitLines(v.StatusLines); len(lines) > 0 {
		last = lines[len(lines)-1]
	}
	switch {
	case strings.Contains(last, `"state":"started"`):
		return "live", colGood, det
	case strings.Contains(last, "synchronizing"):
		return "synchronizing", colWarn, det
	case strings.Contains(last, `"state":"failed"`):
		if reason := failReason(v.StatusLines); reason != "" {
			if guide := errorGuide(reason); guide != "" {
				det = "What to do: " + guide
			} else {
				det = "failure: " + reason
			}
		}
		return "failed", colBad, det
	case state == "hosting" || state == "host" || state == "joined" || state == "lobby" || state == "ready":
		return state, colAccent, det
	}
	return state, colIdle, det
}

func toast(w fyne.Window, msg string) {
	fyne.Do(func() {
		dialog.ShowInformation("Brawlhaus", msg, w)
	})
}

// seatLabelFor maps a room size (2..4) to the Host-card dropdown label.
func seatLabelFor(n int) string {
	if n < 2 || n > 4 {
		n = 2
	}
	return itoa(n) + " players"
}

// backendLabelFor maps a schema backend code to its Settings dropdown label.
func backendLabelFor(code string) string {
	switch launcher.NormalizeBackend(code) {
	case "OGL":
		return "OpenGL"
	case "D3D":
		return "Direct3D 11"
	case "D3D12":
		return "Direct3D 12"
	}
	return "Vulkan"
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

type App interface {
	Refresh() error
	Host() (string, error)
	Join(code string) error
	Launch() (int, error)
	Cancel() error
	Reset() error
	CleanupInstances() []string
	StartRendezvous() launcher.RendezvousStatus
	StopRendezvous(force bool) launcher.RendezvousStatus
	RendezvousStatusView() launcher.RendezvousStatus
	View() launcher.MatchView
	Config() launcher.Config
	SaveConfig(cfg launcher.Config) error
	OpenDolphinConfig(controller bool) (bool, error)
	AutoDetectIn(root string) launcher.DetectedSetup
	OpenLogsFolder(kind string) error
	SettingsHealth() []launcher.ConfigCheck
	OnboardingDone() bool
	MarkOnboardingDone()
	LaunchOffline() error
	GameKeys() []string
	ActiveGameKey() string
}

func refreshGames(sel *widget.Select, l App) {
	// Rebuild options without firing the user-change handler.
	sel.OnChanged = nil
	keys := l.GameKeys()
	sel.Options = keys
	sel.Selected = l.ActiveGameKey()
	sel.Refresh()
	sel.OnChanged = gameSelOnChanged
}

// gameSelOnChanged is wired by Run (kept as a var so refreshGames can
// temporarily detach it during programmatic updates).
var gameSelOnChanged func(string)

func lastLines(s string, n int) string {
	if s == "" {
		return "—"
	}
	parts := splitLines(s)
	if len(parts) > n {
		parts = parts[len(parts)-n:]
	}
	return joinLines(parts)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := []byte{}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func atoiOr(v string, def int) int {
	v = strings.TrimSpace(v)
	if v == "" {
		return def
	}
	n := 0
	for _, c := range v {
		if c < '0' || c > '9' {
			return def
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func splitLines(s string) []string {
	return strings.Split(strings.TrimRight(s, "\n"), "\n")
}

func joinLines(parts []string) string {
	return strings.Join(parts, "\n")
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
