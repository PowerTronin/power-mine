# Power Mine 0.3.0

This release adds local multiplayer, mod compatibility checks and clearer feedback when Minecraft starts or fails to open.

Power Mine 0.3.0 is licensed under [Apache-2.0](https://github.com/PowerTronin/power-mine/blob/v0.3.0/LICENSE). See [NOTICE](https://github.com/PowerTronin/power-mine/blob/v0.3.0/NOTICE) for attribution.

## What's new

- Create and manage local servers from Home or Library. Open the server terminal in a separate window and launch multiple offline players with separate folders.
- Check mods before launch for conflicts, duplicate IDs and missing dependencies. Review available Modrinth downloads before installing them.
- Follow startup from Java checks to graphics initialization. On Windows, the launcher detects the game window and keeps Java console output in **Logs**.
- See suggested next steps for common Java, memory, mod and OpenGL errors. Export logs as a ZIP for troubleshooting.
- Resume interrupted Java downloads and see the selected profile's Java version even when Java is missing from the system PATH.
- On Windows x64, opt into Mesa software rendering per profile for virtual machines without working OpenGL. Supply the Mesa files separately in **Graphics** settings.

## Downloads

| Platform | File |
| --- | --- |
| Windows x64 installer | `power-mine-0.3.0-windows-amd64-installer.exe` |
| Windows x64 portable | `power-mine-0.3.0-windows-amd64.exe` |
| Linux x86_64 AppImage | `power-mine-0.3.0-linux-x86_64.appimage` |
| Debian / Ubuntu amd64 | `power-mine_0.3.0_amd64.deb` |
| Fedora / RPM x86_64 | `power-mine-0.3.0-1.x86_64.rpm` |

Each file has a matching `.sha256` checksum. On Linux, make the AppImage executable before launching it.

Power Mine is a preview release with offline accounts. Microsoft sign-in is unavailable. Use offline servers only on trusted networks.

[All changes since 0.2.0](https://github.com/PowerTronin/power-mine/compare/v0.2.0...v0.3.0)
