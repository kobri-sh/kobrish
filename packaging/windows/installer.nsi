; KobriSH installer for Windows (NSIS 3, built by scripts/build.sh windows).
;
; Installs for the current user only (no administrator rights) into
; %LOCALAPPDATA%\Programs\KobriSH, picks the x64 or ARM64 build for the PC,
; and adds Start menu / desktop shortcuts and an "Apps & features" entry.
; Installing a newer build over an older one updates it in place. Uninstalling
; asks whether to delete the user's data (%AppData%\kobrish: vault and
; settings) too; it keeps them unless told otherwise, and always when silent.
;
; Defines passed by build.sh: VERSION (1.0.0), BUILD (1), LABEL (1.0.0 Beta-1), SRCDIR (folder with the
; two .exe files and kobrish.ico), EXE_X64, EXE_ARM64, OUTFILE.

Unicode true
SetCompressor /SOLID lzma
RequestExecutionLevel user

!include "MUI2.nsh"
!include "x64.nsh"
!include "FileFunc.nsh"

!define APPNAME "KobriSH"
!define EXENAME "kobrish.exe"
; Never change: Windows finds an existing installation by this key.
!define UNINSTKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\app.kobrish"

Name "${APPNAME}"
OutFile "${OUTFILE}"
InstallDir "$LOCALAPPDATA\Programs\${APPNAME}"
InstallDirRegKey HKCU "${UNINSTKEY}" "InstallLocation"
BrandingText "${APPNAME} ${LABEL}"

VIProductVersion "${VERSION}.${BUILD}"
VIAddVersionKey /LANG=1033 "ProductName" "${APPNAME}"
VIAddVersionKey /LANG=1033 "FileDescription" "${APPNAME} installer"
VIAddVersionKey /LANG=1033 "FileVersion" "${VERSION}.${BUILD}"
VIAddVersionKey /LANG=1033 "ProductVersion" "${VERSION}.${BUILD}"
VIAddVersionKey /LANG=1033 "LegalCopyright" "Copyright 2026 The ${APPNAME} Authors. Apache License 2.0"

!define MUI_ICON "${SRCDIR}\kobrish.ico"
!define MUI_UNICON "${SRCDIR}\kobrish.ico"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\${EXENAME}"
; The language chosen is kept with the "Apps & features" entry, so the
; uninstaller speaks it too and an update doesn't ask again.
!define MUI_LANGDLL_REGISTRY_ROOT HKCU
!define MUI_LANGDLL_REGISTRY_KEY "${UNINSTKEY}"
!define MUI_LANGDLL_REGISTRY_VALUENAME "InstallerLanguage"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "Arabic"

LangString DesktopIcon ${LANG_ENGLISH} "Create a desktop shortcut?"
LangString DesktopIcon ${LANG_ARABIC} "هل تريد إنشاء اختصار على سطح المكتب؟"
LangString AppRunning ${LANG_ENGLISH} "Close ${APPNAME} and click Retry."
LangString AppRunning ${LANG_ARABIC} "أغلق ${APPNAME} ثم اضغط إعادة المحاولة."

LangString DeleteData ${LANG_ENGLISH} "Also delete your saved servers, passwords, keys and settings?$\r$\n$\r$\nThis can't be undone. Choose No to keep them for the next installation."
LangString DeleteData ${LANG_ARABIC} "هل تريد أيضًا حذف الخوادم وكلمات المرور والمفاتيح والإعدادات المحفوظة؟$\r$\n$\r$\nلا يمكن التراجع عن ذلك. اختر لا للاحتفاظ بها للتثبيت القادم."

Function .onInit
  ; Ask for English or Arabic, with the language Windows uses preselected.
  !insertmacro MUI_LANGDLL_DISPLAY
FunctionEnd

Function un.onInit
  !insertmacro MUI_UNGETLANGUAGE
FunctionEnd

Section "Install"
  SetOutPath "$INSTDIR"
  ; The running app locks its .exe: ask to close it before replacing it.
retry:
  ClearErrors
  ${If} ${IsNativeARM64}
    File "/oname=${EXENAME}" "${SRCDIR}\${EXE_ARM64}"
  ${Else}
    File "/oname=${EXENAME}" "${SRCDIR}\${EXE_X64}"
  ${EndIf}
  ${If} ${Errors}
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(AppRunning)" IDRETRY retry
    Abort
  ${EndIf}
  File "${SRCDIR}\kobrish.ico"
  File "${SRCDIR}\LICENSE.txt"
  File "${SRCDIR}\NOTICE.txt"
  File "${SRCDIR}\THIRD-PARTY-LICENSES.txt"

  WriteUninstaller "$INSTDIR\uninstall.exe"
  CreateShortcut "$SMPROGRAMS\${APPNAME}.lnk" "$INSTDIR\${EXENAME}" "" "$INSTDIR\kobrish.ico"
  IfSilent +3
  MessageBox MB_YESNO|MB_ICONQUESTION "$(DesktopIcon)" IDNO +2
  CreateShortcut "$DESKTOP\${APPNAME}.lnk" "$INSTDIR\${EXENAME}" "" "$INSTDIR\kobrish.ico"

  WriteRegStr HKCU "${UNINSTKEY}" "DisplayName" "${APPNAME}"
  WriteRegStr HKCU "${UNINSTKEY}" "DisplayVersion" "${LABEL}"
  WriteRegStr HKCU "${UNINSTKEY}" "DisplayIcon" "$INSTDIR\kobrish.ico"
  WriteRegStr HKCU "${UNINSTKEY}" "Publisher" "${APPNAME}"
  WriteRegStr HKCU "${UNINSTKEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTKEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINSTKEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTKEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTKEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKCU "${UNINSTKEY}" "EstimatedSize" "$0"
SectionEnd

!macro DeleteDataFolder DIR
  Delete "${DIR}\vault.bin"
  Delete "${DIR}\prefs.json"
  Delete "${DIR}\vault.lock"
  Delete "${DIR}\session.lock"
  Delete "${DIR}\.tmp-*"
  RMDir "${DIR}"
!macroend

Section "Uninstall"
  ; The running app locks its .exe, and would go on using the data.
unretry:
  ClearErrors
  Delete "$INSTDIR\${EXENAME}"
  ${If} ${Errors}
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(AppRunning)" /SD IDCANCEL IDRETRY unretry
    Abort
  ${EndIf}
  Delete "$INSTDIR\kobrish.ico"
  Delete "$INSTDIR\LICENSE.txt"
  Delete "$INSTDIR\NOTICE.txt"
  Delete "$INSTDIR\THIRD-PARTY-LICENSES.txt"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\${APPNAME}.lnk"
  Delete "$DESKTOP\${APPNAME}.lnk"
  DeleteRegKey HKCU "${UNINSTKEY}"

  ; Only asked when there is something to delete. The app's own files are named
  ; one by one, so anything else in the folder stays.
  ${If} ${FileExists} "$APPDATA\kobrish\vault.bin"
  ${OrIf} ${FileExists} "$APPDATA\kobrish\prefs.json"
    MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "$(DeleteData)" /SD IDNO IDNO keepdata
    !insertmacro DeleteDataFolder "$APPDATA\kobrish"
keepdata:
  ${EndIf}
  RMDir /r "$LOCALAPPDATA\kobrish" ; temporary copies of opened files
SectionEnd
