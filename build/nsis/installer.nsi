; Brawlhaus — Windows installer (NSIS 3)
Unicode true
!define APPNAME "Brawlhaus"
!define EXEC "Brawlhaus.exe"
!define SERVEREXEC "brawlhaus-server.exe"
Name "${APPNAME}"
OutFile "..\..\brawlhaus-1.1.0-windows-setup.exe"
InstallDir "$PROGRAMFILES64\Brawlhaus"
RequestExecutionLevel admin
SetCompressor /SOLID lzma
Icon "icon.ico"
UninstallIcon "icon.ico"

LicenseText "Brawlhaus is licensed under the GNU GPL v3."
LicenseData "license.txt"

Page license
Page directory
Page instfiles
UninstPage uninstConfirm
UninstPage instfiles

Section "Install"
  SetOutPath "$INSTDIR"
  File "..\bin\Brawlhaus.exe"
  File "..\bin\brawlhaus-server.exe"
  WriteUninstaller "$INSTDIR\Uninstall.exe"

  CreateDirectory "$SMPROGRAMS\${APPNAME}"
  CreateShortcut "$SMPROGRAMS\${APPNAME}\${APPNAME}.lnk" "$INSTDIR\${EXEC}"
  CreateShortcut "$SMPROGRAMS\${APPNAME}\Rendezvous Server.lnk" "$INSTDIR\${SERVEREXEC}" "" "$INSTDIR\${SERVEREXEC}" 0 SW_SHOWMINIMIZED

  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\Brawlhaus" "DisplayName" "${APPNAME}"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\Brawlhaus" "DisplayVersion" "1.1.0"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\Brawlhaus" "Publisher" "Brawlhaus contributors"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\Brawlhaus" "UninstallString" "$INSTDIR\Uninstall.exe"
SectionEnd

Section "Uninstall"
  Delete "$INSTDIR\${EXEC}"
  Delete "$INSTDIR\${SERVEREXEC}"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  RMDir "$SMPROGRAMS\${APPNAME}"
  DeleteRegKey HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\Brawlhaus"
SectionEnd
