# Third-party licensing

| Component | License / status |
| --- | --- |
| VoiceType source | GPL-3.0-or-later, selected for compatibility with in-process TinyASR linking |
| TinyASR source and C API | GPL-3.0-or-later; official source pinned in `native/tinyasr/UPSTREAM_REVISION` |
| Wails v3 | MIT; pinned to v3.0.0 |
| TinyASR model files | Hugging Face model repository identifies the model as GPL-3.0; packs are external and should be reviewed before redistribution |

TinyASR source is included under its upstream GPL-3.0-or-later license. The pinned source revision is recorded in `native/tinyasr/UPSTREAM_REVISION`; its `LICENSE` and `README.md` are preserved there. Static linking creates distribution obligations under GPL-3.0-or-later. Provide corresponding source and notices when distributing VoiceType. Model weights are not included in the application and have their own repository terms; review those terms before redistribution.
