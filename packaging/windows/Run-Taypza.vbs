Option Explicit
Dim fso, shell, baseDir, appPath, dataDir, modelsDir
Set fso = CreateObject("Scripting.FileSystemObject")
Set shell = CreateObject("WScript.Shell")
baseDir = fso.GetParentFolderName(WScript.ScriptFullName)
appPath = fso.BuildPath(baseDir, "taypza.exe")
dataDir = fso.BuildPath(baseDir, "data")
modelsDir = fso.BuildPath(dataDir, "models")
If Not fso.FileExists(appPath) Then
  MsgBox "taypza.exe was not found next to Run-Taypza.vbs. Extract the complete ZIP archive and try again.", vbCritical, "Taypza"
  WScript.Quit 1
End If
If Not fso.FolderExists(dataDir) Then fso.CreateFolder(dataDir)
If Not fso.FolderExists(modelsDir) Then fso.CreateFolder(modelsDir)
shell.Environment("Process")("TAYPZA_DATA_DIR") = dataDir
shell.CurrentDirectory = baseDir
shell.Run Chr(34) & appPath & Chr(34), 1, False
