# Power Mine

Power Mine is a Go + Wails desktop launcher for Minecraft Java Edition.

The current preview targets desktop Linux, Windows, and macOS with local profile management, offline player mode, Java runtime setup, Minecraft installation and launch, Modrinth browsing, local mod management, logs, and Modrinth `.mrpack` import/export.

## Checking Java for a profile

The Java tile on **Home** shows the runtime for the selected profile. Power
Mine looks for its managed Temurin runtime first, then checks the fallback
executable for a compatible Java version. If neither is available, the profile
shows which Java version to install.

**Settings → Check Java** tests only the saved fallback executable. The default
value `java` needs Java on the system PATH. Profiles with a working managed
runtime can launch even if this check fails.

## Resuming a Java download

If a Java installation stops, choose **Install Java** again for the same version.
Power Mine keeps the partial archive in `runtimes/temurin-<version>/downloads`
under the launcher data directory. The desktop app and headless installer share
this folder. Only one process can install a given Java version at a time.

The archive download has no overall time limit. After 90 seconds without data
the launcher retries, up to three attempts in total. If the server ignores the
requested byte range, the launcher starts the file again. Power Mine verifies
the complete archive's size and SHA-256 before extraction.

## Tracking a client launch

After **Play**, follow Java checks, file preparation, client startup and graphics
initialization on **Home** or in **Library**. **Logs** records each transition.
For local multiplayer, each row in **Players** shows that player's current step.

On Windows, Power Mine starts Java without a separate console. Open **Logs**
to see game output and errors. The local server still accepts commands from
the launcher.

On Windows, Power Mine checks for a visible GLFW or LWJGL window owned by the
launched Java process for up to two minutes. **Minecraft window opened** means
the game created a visible window. The main menu may still be loading.
On Linux and macOS, progress comes from the game logs and ends at resource
loading when the client reports it. If neither a window nor resource loading
is detected within two minutes, the launcher reports an unknown window status
and leaves the process running.

## Checking mods before launch

Before **Play** or **Join server**, the desktop launcher reads enabled client
JARs for Fabric, Quilt, Forge and NeoForge. It checks declared loader and
version requirements, duplicate IDs, required dependencies and explicit
conflicts. It uses the selected Java runtime and, for returning local players,
the player's own mods folder. The check runs locally and leaves files intact.

If there are issues, review the file names, choose **Manage mods** or search
for a missing dependency on Modrinth. **Cancel** stops the launch. **Launch
anyway** bypasses the warning once. Existing player folders are independent
of the profile, so their warnings show the folder to inspect.

Choose **Review missing mods** to look up missing IDs on Modrinth. Review the
destination, versions, file sizes and skipped IDs before choosing **Install**.
The preview includes required libraries and downloads no JARs. It matches
project slugs to mod IDs, treating underscores and hyphens alike. Ambiguous
matches and disabled mods need manual review. Each batch covers up to 32 files.

After confirmation, the launcher checks the size, checksum and mod metadata
of the staged files. It rejects new conflicts and leaves existing files in
place. The launcher checks the mods folder again and waits for **Launch**.
For returning players the installation applies only to their own copy.

The check understands common numeric constraints and Maven ranges. It skips
unknown version expressions and cannot detect every runtime conflict.
Bundled providers are indexed up to three levels and 32 MiB per outer JAR.
Vanilla and headless launches keep their existing behavior.

## Diagnosing a client crash

The desktop launcher looks for common errors in the game output, new lines
in `logs/latest.log`, and the newest changed Minecraft or JVM crash report.
It shows a suggested fix after the client exits. Open **Logs → Launch** for
the original output or **Logs → Game files** for a profile's reports.

- **Memory** — Check **Profile settings → Max memory MB**. A full Java heap
  may need a higher limit if RAM is available. If Java cannot reserve memory,
  close other applications or lower the limit.
- **Mods** — Check for duplicate mods, missing dependencies, incompatible
  versions and Mixin failures. Fabric may identify the missing mod by ID.
- **Java** — A class version error can identify the minimum Java version
  needed by the game or a mod. Check the profile runtime and mod requirements.

The error banner names the affected profile. **Adjust memory** focuses its
maximum memory field. **Manage mods** opens its mod list. If the loader gives
a missing mod ID, **Find … on Modrinth** searches for compatible builds and
leaves installation to you.

When a newer Java version is required, **Install and use Java** downloads or
reuses that runtime and selects it for this profile after validation. The
selection persists across restarts. To undo it, open **Profile settings →
Use Minecraft default Java**. This keeps the downloaded runtime available.
Profiles that require Java 8 keep that requirement.

When the cause is unknown, the launcher keeps the original exit error.

### OpenGL launch errors

If Minecraft cannot create its window, the desktop launcher checks the game
output and the latest log for GLFW errors 65542 and 65543 mentioning OpenGL.
On Windows x64, **Graphics settings** in the error banner opens the affected
profile's renderer selector. Choose a renderer and save to change it.
Open **Logs → Launch** to review the error. Check that your graphics driver
supports the OpenGL version required by the game. For a virtual machine, also
check the virtual display adapter, guest driver, and 3D acceleration settings.

### Software rendering on Windows x64

For VMs without working OpenGL, choose **Settings → Graphics → Software
rendering (Mesa LLVMpipe)** on the client profile. System graphics remains
the default. No renderer is downloaded or enabled automatically.

1. Install the required Java version through Power Mine. The Mesa setup uses
   a separate copy of the managed runtime.
2. Extract a trusted Mesa build. The Windows 10 QXL test used the
   [Mesa 26.3.3 MinGW release](https://github.com/pal1000/mesa-dist-win/releases/tag/26.3.3).
   Select **Choose Mesa folder** and pick the extracted `x64` directory
   containing `opengl32.dll` and `libgallium_wgl.dll`. These libraries run
   as native code. Checking their architecture does not verify the publisher.
3. Click **Save**, then **Play**. F3 in a world should show `llvmpipe`.
   Try four chunks of render distance and a 30 FPS cap to reduce CPU load.

Profiles using the same managed Java build share the Mesa copy. Replacing
its libraries affects those software-rendered profiles on the next launch.
After a Java update, the new runtime may need Mesa setup again. If Mesa is
missing, the launcher explains which Java version needs it before you play.
Choose **System graphics** and **Save** to switch back. The choice applies
to Play, local player sessions and headless client launches. It leaves
server processes and the Windows graphics driver unchanged.

## Local multiplayer

On **Home → Local multiplayer**, choose an installed client profile and a local
server with the same Minecraft version (Quick Play requires 1.20 or newer).
Use **Start server**, enter an offline name, then click **Join server**.
Repeat with another name to run multiple clients from one profile. Each client
uses the profile's own memory limit. **Stop** closes only that player's process.
The running indicator tracks the Java process. Check the server terminal for
confirmed joins and disconnects. Use an offline server only on a trusted network.

Each player has a persistent game folder under
`players/<profile-id>/<offline-uuid>` in the launcher data directory. Power Mine
copies the profile's mods on first use and leaves existing player folders alone.
Player launches do not change the default account. Each row shows the port
assigned to the optional Fabric agent. A port assignment does not install the mod.

## Releases

Preview builds are published on GitHub Releases.

- [GitHub Releases](https://github.com/PowerTronin/power-mine/releases/latest) provides Linux and Windows packages with SHA-256 checksums. On macOS, build from source.
- Linux builds are published as `power-mine-<version>-linux-x86_64.appimage`, `power-mine_<version>_amd64.deb`, and `power-mine-<version>-1.x86_64.rpm`.
- Windows amd64 builds are published as `power-mine-<version>-windows-amd64-installer.exe` and `power-mine-<version>-windows-amd64.exe`.
- Local Linux packaging is available through `make appimage`, `make deb`, and `make rpm`; files are written to `dist/`.
- Local Windows packaging is available through `make windows` on Windows with NSIS installed; files are written to `dist/`.

## Codex Tool

Power Mine includes a local Codex diagnostics tool for Minecraft mod development. It can inspect launcher profiles, read mod jar metadata, check loader/Minecraft compatibility, verify Fabric dependency metadata, validate models/textures/recipes, scaffold a minimal Fabric mod, and scan either recent logs or only logs from the latest launcher run.

The headless launcher path used by the Codex tool can create, install, repair, and launch Vanilla, Fabric, Quilt, Forge, and NeoForge profiles. Forge support includes legacy installers such as Forge `1.7.10-10.13.4.1614-1.7.10`, whose installer metadata is stored in `install_profile.json` instead of a separate `version.json`.

The Codex tool also has an experimental Fabric in-game agent for Minecraft `1.20.1`. The agent is a client-side mod that exposes a localhost API while a singleplayer world is loaded. Codex can use it to read player/world state, inspect inventory slots, check held-item and block render models, capture a screenshot, verify crafting grids through Minecraft's `RecipeManager`, select a hotbar slot, and place or break blocks in an integrated singleplayer world.

For repeated mod work, `agent-smoke-test` combines the static jar/profile checks with runtime agent checks in one JSON report. It can optionally launch a profile with Quick Play, wait until the agent reports a loaded world, put a mod item into the hotbar, check inventory, held item rendering, screenshot nonblank state, a concrete crafting recipe, and a block place/render/cleanup cycle.

CLI examples:

```bash
python3 tools/codex/power_mine_mcp.py --pretty list-profiles
python3 tools/codex/power_mine_mcp.py --pretty create-profile "Codex 1.20.1" --install
python3 tools/codex/power_mine_mcp.py --pretty diagnose-profile
python3 tools/codex/power_mine_mcp.py --pretty diagnose-profile --log-scope latest_run
python3 tools/codex/power_mine_mcp.py --pretty wait-profile-ready <profile-id>
python3 tools/codex/power_mine_mcp.py --pretty scaffold-fabric-mod ./example-mod example_mod
python3 tools/codex/power_mine_mcp.py --pretty diagnose-mod /path/to/mod.jar --profile-id <profile-id>
python3 tools/codex/power_mine_mcp.py --pretty diagnose-mod-content /path/to/mod.jar
python3 tools/codex/power_mine_mcp.py --pretty import-mod /path/to/mod.jar --profile-id <profile-id>
python3 tools/codex/power_mine_mcp.py --pretty build-agent
python3 tools/codex/power_mine_mcp.py --pretty install-agent --profile-id <profile-id>
python3 tools/codex/power_mine_mcp.py --pretty repair-profile <profile-id>
python3 tools/codex/power_mine_mcp.py --pretty launch-profile <profile-id>
python3 tools/codex/power_mine_mcp.py --pretty launch-profile <profile-id> --quick-play-singleplayer "Codex World"
python3 tools/codex/power_mine_mcp.py --pretty agent-smoke-test <profile-id> --launch --quick-play-singleplayer "Codex World"
python3 tools/codex/power_mine_mcp.py --pretty agent-smoke-test <profile-id> --jar-path /path/to/mod.jar --give-item example_mod:sample_item --recipe-items minecraft:emerald --expected-output example_mod:sample_item --block example_mod:sample_block
python3 tools/codex/power_mine_mcp.py --pretty agent-state
python3 tools/codex/power_mine_mcp.py --pretty agent-inventory
python3 tools/codex/power_mine_mcp.py --pretty agent-give-item example_mod:sample_item --count 1 --slot 0
python3 tools/codex/power_mine_mcp.py --pretty agent-held-item-render --hand main
python3 tools/codex/power_mine_mcp.py --pretty agent-screenshot
python3 tools/codex/power_mine_mcp.py --pretty agent-recipe-check "minecraft:oak_log" --width 1 --height 1 --expected-output minecraft:oak_planks
python3 tools/codex/power_mine_mcp.py --pretty agent-place-block 0 64 0 --block minecraft:stone
python3 tools/codex/power_mine_mcp.py --pretty agent-break-block 0 64 0
```

The same script can run as an MCP server for Codex:

```bash
python3 tools/codex/power_mine_mcp.py mcp
```

On this development machine it is also installed as the local Codex plugin `power-mine@personal`.

## License

Power Mine 0.3.0 uses the Apache License 2.0. See [LICENSE](LICENSE) and
[NOTICE](NOTICE) for license terms and attribution. Run `power-mine --license`
to read both files from the packaged launcher.

## Development

Requirements:

- Go
- Node.js 20.19+ or 22.12+ and npm
- Wails v2 CLI
- NSIS for Windows installer builds

Useful commands:

- `./start-power-mine.sh` starts the launcher from macOS/Linux terminal.
- Double-click `Start Power Mine.command` on macOS to start the launcher.
- `make launch` runs the same local launcher script.
- `go test ./...` runs backend tests.
- `npm --prefix frontend run build` builds the frontend.
- `wails dev` starts the desktop app in development mode.
- `wails build` creates a production build.
- `make appimage` creates `dist/power-mine-<version>-linux-<arch>.appimage`.
- `make deb` creates `dist/power-mine_<version>_<arch>.deb`.
- `make rpm` creates `dist/power-mine-<version>-<release>.<arch>.rpm`.
- `make windows` creates `dist/power-mine-<version>-windows-amd64-installer.exe` and `dist/power-mine-<version>-windows-amd64.exe` on Windows.
- `make agent` builds the Fabric in-game Codex agent at `agent/build/libs/power-mine-agent-0.3.0.jar`.
- `python3 tools/codex/power_mine_mcp.py --pretty diagnose-profile` runs headless mod diagnostics for Codex/local automation.
- `python3 tools/codex/power_mine_mcp.py --pretty install-java 8` installs the managed Java 8 runtime used by legacy Minecraft and Forge profiles.
- `python3 tools/codex/power_mine_mcp.py --pretty install-agent --profile-id <profile-id>` installs the built agent into a Fabric `1.20.1` profile.
- `python3 tools/codex/power_mine_mcp.py --pretty launch-profile <profile-id> --quick-play-singleplayer "World Name"` launches Minecraft and asks Quick Play to open an existing singleplayer world.
- `python3 tools/codex/power_mine_mcp.py --pretty agent-smoke-test <profile-id> --launch --quick-play-singleplayer "World Name"` runs the combined Codex runtime smoke test.
- `./build/bin/power-mine headless repair-profile <profile-id>` repairs a profile without opening the GUI.

Forge and NeoForge profile installation automatically prepares the required managed Java runtime when it is missing. Legacy Minecraft versions such as `1.7.10` require Java 8, so the first install may download Temurin 8 before running the Forge installer.

On Ubuntu 24.04 or another distro that provides WebKitGTK 4.1 instead of 4.0, install `libwebkit2gtk-4.1-dev`; `make appimage` will automatically pass the Wails build tag `webkit2_41` when that package is detected.

## Release Checklist

1. Update the version in `app.go`, `wails.json` (`info.productVersion`), the frontend, Minecraft launch arguments, the Fabric agent and the Codex tool. Update the changelog and release notes.
2. Run `npm --prefix frontend ci`.
3. Run `make test` to build the embedded frontend and run the Go and Python tests.
4. Run `wails build`.
5. Run `make appimage`, `make deb`, and `make rpm` on Linux.
6. Run `make windows` on Windows.
7. Upload the generated files from `dist/` as release assets.

GitHub Actions can build the Linux and Windows packages without a local Go/Wails setup:

1. Open **Actions**.
2. Run **Linux Packages** manually to get the `power-mine-linux-packages` artifact.
3. Run **Windows Packages** manually to get the `power-mine-windows-amd64` artifact.
4. Or publish a GitHub Release; the workflows attach Linux and Windows package files from `dist/` to that release automatically.

Package smoke-test steps are documented in `docs/release-smoke-tests.md`.

The design and implementation plan live under `docs/superpowers/`.
