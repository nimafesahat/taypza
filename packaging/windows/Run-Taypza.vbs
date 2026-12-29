Option Explicit
Dim fso, shell, baseDir, appPath, dataDir
Set fso = CreateObject("Scripting.FileSystemObject")
Set shell = CreateObject("WScript.Shell")
baseDir = fso.GetParentFolderName(WScript.ScriptFullName)
appPath = fso.BuildPath(baseDir, "taypza.exe")
dataDir = fso.BuildPath(baseDir, "data")
If Not fso.FolderExists(dataDir) Then fso.CreateFolder(dataDir)
If Not fso.FolderExists(fso.BuildPath(dataDir, "models")) Then _
  fso.CreateFolder(fso.BuildPath(dataDir, "models"))
shell.Environment("Process")("TAYPZA_DATA_DIR") = dataDir
shell.Run Chr(34) & appPath & Chr(34), 0, False
