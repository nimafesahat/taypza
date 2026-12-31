Unicode true
!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "x64.nsh"

!ifndef APP_VERSION
!define APP_VERSION "0.1.0"
!endif
!ifndef PROJECT_ROOT
!define PROJECT_ROOT "${__FILEDIR__}../.."
!endif
!ifndef OUT_DIR
!define OUT_DIR "${PROJECT_ROOT}/dist/windows"
!endif

!define APP_NAME "Taypza"
!define APP_PUBLISHER "Taypza"
!define APP_EXE "taypza.exe"
!define APP_UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Taypza"
!define APP_VERSION_4 "${APP_VERSION}.0"

Name "${APP_NAME} ${APP_VERSION}"
Caption "${APP_NAME} ${APP_VERSION} Setup"
OutFile "${OUT_DIR}/Taypza-Setup-${APP_VERSION}-win-x64.exe"
InstallDir "$LOCALAPPDATA\Programs\Taypza"
InstallDirRegKey HKCU "Software\Taypza" "InstallDir"
RequestExecutionLevel user
SetCompressor /SOLID lzma
ShowInstDetails show
ShowUnInstDetails show
BrandingText "${APP_NAME} ${APP_VERSION}"

VIProductVersion "${APP_VERSION_4}"
VIAddVersionKey /LANG=1033 "ProductName" "${APP_NAME}"
VIAddVersionKey /LANG=1033 "ProductVersion" "${APP_VERSION_4}"
VIAddVersionKey /LANG=1033 "FileVersion" "${APP_VERSION_4}"
VIAddVersionKey /LANG=1033 "FileDescription" "${APP_NAME} Setup"
VIAddVersionKey /LANG=1033 "CompanyName" "${APP_PUBLISHER}"
VIAddVersionKey /LANG=1033 "LegalCopyright" "Copyright (C) 2026 Taypza contributors. GPL-3.0-or-later."
VIAddVersionKey /LANG=1033 "OriginalFilename" "Taypza-Setup-${APP_VERSION}-win-x64.exe"

!define MUI_ABORTWARNING
!define MUI_ICON "${PROJECT_ROOT}/assets/branding/taypza.ico"
!define MUI_UNICON "${PROJECT_ROOT}/assets/branding/taypza.ico"
!define MUI_WELCOMEPAGE_TITLE "Install Taypza"
!define MUI_WELCOMEPAGE_TEXT "Install Taypza, the private offline voice-typing widget. Your settings and speech models are kept in your user profile."
!define MUI_FINISHPAGE_RUN "$INSTDIR\${APP_EXE}"
!define MUI_FINISHPAGE_RUN_TEXT "Launch Taypza now"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "${PROJECT_ROOT}/LICENSE"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_OK|MB_ICONSTOP "${APP_NAME} requires 64-bit Windows 10 or Windows 11."
    Abort
  ${EndIf}
  SetRegView 64
FunctionEnd

Function un.onInit
  SetRegView 64
FunctionEnd

Section "Taypza application" SEC_APP
  SectionIn RO
  SetShellVarContext current
  SetOutPath "$INSTDIR"
  File "${PROJECT_ROOT}/bin/taypza.exe"
  File "${PROJECT_ROOT}/packaging/windows/README-models.txt"
  File "${PROJECT_ROOT}/LICENSE"

  ; The installer ships Microsoft's official Evergreen WebView2 bootstrapper.
  File "${PROJECT_ROOT}/packaging/windows/webview2/MicrosoftEdgeWebview2Setup.exe"

  CreateDirectory "$APPDATA\Taypza\models"
  CreateDirectory "$SMPROGRAMS\Taypza"
  CreateShortcut "$SMPROGRAMS\Taypza\Taypza.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0
  CreateShortcut "$DESKTOP\Taypza.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0
  CreateShortcut "$SMPROGRAMS\Taypza\Model setup.lnk" "$INSTDIR\README-models.txt"

  WriteRegStr HKCU "Software\Taypza" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "Software\Taypza" "Version" "${APP_VERSION}"
  WriteRegStr HKCU "${APP_UNINSTALL_KEY}" "DisplayName" "${APP_NAME}"
  WriteRegStr HKCU "${APP_UNINSTALL_KEY}" "DisplayVersion" "${APP_VERSION}"
  WriteRegStr HKCU "${APP_UNINSTALL_KEY}" "Publisher" "${APP_PUBLISHER}"
  WriteRegStr HKCU "${APP_UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${APP_UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\${APP_EXE}"
  WriteRegStr HKCU "${APP_UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${APP_UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${APP_UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${APP_UNINSTALL_KEY}" "NoRepair" 1
  WriteUninstaller "$INSTDIR\Uninstall.exe"

  ; Install or update the Evergreen WebView2 Runtime. A non-zero exit code does
  ; not roll back the app installation, but it is shown to the user instead of
  ; being silently ignored.
  DetailPrint "Installing or updating Microsoft Edge WebView2 Runtime..."
  ExecWait '"$INSTDIR\MicrosoftEdgeWebview2Setup.exe" /silent /install' $0
  Delete "$INSTDIR\MicrosoftEdgeWebview2Setup.exe"
  ${If} $0 != 0
    MessageBox MB_OK|MB_ICONEXCLAMATION "Taypza could not install or update the Microsoft Edge WebView2 Runtime (exit code $0).$\r$\n$\r$\nTaypza needs WebView2 to display its interface. Install it manually from https://developer.microsoft.com/microsoft-edge/webview2/ and then start Taypza."
  ${EndIf}
SectionEnd

Section "Uninstall"
  SetShellVarContext current
  Delete "$DESKTOP\Taypza.lnk"
  Delete "$SMPROGRAMS\Taypza\Taypza.lnk"
  Delete "$SMPROGRAMS\Taypza\Model setup.lnk"
  RMDir "$SMPROGRAMS\Taypza"
  Delete "$INSTDIR\${APP_EXE}"
  Delete "$INSTDIR\README-models.txt"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\MicrosoftEdgeWebview2Setup.exe"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "${APP_UNINSTALL_KEY}"
  DeleteRegKey HKCU "Software\Taypza"
  ; Deliberately preserve %APPDATA%\Taypza (settings and downloaded models).
SectionEnd
