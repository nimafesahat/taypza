TAYPZA — SPEECH MODEL SETUP
===========================

Taypza's application is installed, but speech-recognition model files are not
bundled with this release. This keeps the installer small and respects the
separate distribution terms of the model files.

For Persian and English with automatic language detection, place these files
in the following folder:

  %APPDATA%\Taypza\models\

Required files:
  en-fa.tzf          TinyASR English/Persian recognizer pack
  silero_vad.onnx    Voice activity detection model
  tinylid.bin        Automatic Persian/English language detector (about 4.4 MB)

Official model repository:
  https://huggingface.co/TelegramMessenger/TinyASR/tree/main/models

Download the .gz versions and decompress them. Keep the filenames shown above.
Taypza does not download models automatically and keeps recognition on-device.

For model/license details, see the project's documentation and the model
repository's own license/terms. If Auto detection is unavailable, verify that
all three files are present. Manual language selection still requires the
recognizer and VAD files.

The uninstaller intentionally does not delete this folder, your settings, or
your downloaded models.
