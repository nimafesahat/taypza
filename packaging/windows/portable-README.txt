TAYPZA PORTABLE — WINDOWS 10/11 x64
==================================

1. Extract the complete ZIP to a writable folder (for example, Documents\Taypza).
2. Double-click Run-Taypza.vbs. It launches Taypza without opening a console.
3. The portable launcher keeps settings and models inside this folder:

     .\data\settings.json
     .\data\models\

Speech models are not bundled. For Persian/English recognition, download the
official model files from:
  https://huggingface.co/TelegramMessenger/TinyASR/tree/main/models

Decompress and place these files in .\data\models\:
  en-fa.tzf
  silero_vad.onnx
  tinylid.bin  (needed for Auto language detection)

Taypza requires the Microsoft Edge WebView2 Runtime. Windows 11 usually has it;
on Windows 10, install the Evergreen Runtime if it is missing:
  https://developer.microsoft.com/microsoft-edge/webview2/

No administrator rights are required. To remove the portable copy, close
Taypza and delete this extracted folder. Your portable settings/models are
stored here and are not shared with an installed copy.
