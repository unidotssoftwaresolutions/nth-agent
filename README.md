# nth-agent

nth-agent is an MCP server that lets your AI tool use the phone on your desk: an Android phone or emulator, an iPhone, or an
iOS simulator. Your AI tool sees the screen, taps, types, opens your app and reads its log. It runs on your own computer.

When it has done something worth repeating, ask it to save that as a test.

![An AI tool uses an app on a real iPhone, saves what it did as a test, and NthCase runs that test again](https://raw.githubusercontent.com/unidotssoftwaresolutions/nth-agent/main/assets/save-it-as-a-test.gif)

*Claude Code uses an app on an iPhone, saves that as a test, and NthCase runs it on a simulator. Sped up.*

It is for people who build or test mobile apps and work with Claude Code, Claude Desktop, Grok Build (formerly Cursor), VS Code
with Copilot or Codex. Using your phone needs no NthCase account. An iPhone or a simulator needs a Mac with Xcode; an Android phone works from
macOS, Linux or Windows.

To add it to **Claude Code**, run this in a terminal:

```
claude mcp add --scope user nthcase-phone -- npx -y nthcase-agent@latest mcp
```

For **Claude Desktop, Grok Build, VS Code or Codex**, this prints the line or the file to add:

```
npx nthcase-agent@latest mcp setup
```

Then ask your AI tool: *"What is on my phone's screen?"* If something is missing, the answer says what to do. *Use it from
your AI tool*, below, has what to install first, and what your AI tool sees.

## From one try to a test you can run again

Your AI tool can save what it did as a test in [NthCase](https://nthcase.com), our testing platform. NthCase then runs it whenever
you want, on our devices or on your own: the same agent offers your phones to it, which starts at *Set up a computer*, below.
Saving a test needs an NthCase account, and running it needs a plan. Using your phone from your AI tool needs neither.

## Use it from your AI tool

![Two AI tools play chess against each other on two real phones, a Samsung and an iPhone](https://raw.githubusercontent.com/unidotssoftwaresolutions/nth-agent/main/assets/two-ais-play-chess.gif)

*Two AI tools play each other on two real phones. Sped up, with no cuts.*

Claude Code, Claude Desktop, Grok Build, VS Code with Copilot and Codex can look at the Android phone or the iPhone on your
desk, or the iOS Simulator on your Mac, and use it for you. No account and no Appium. You need **Node 18 or newer,** which
`npx` comes with, and one of these three.

**An Android phone or emulator.** Nothing is installed on it.

1. **adb, the program that talks to Android phones.** To install it:
   - on a Mac with Homebrew, run this in a terminal: `brew install --cask android-platform-tools`
   - on Windows, run this in a terminal: `winget install Google.PlatformTools`
   - anywhere else, download SDK Platform-Tools from https://developer.android.com/tools/releases/platform-tools, open the
     zip file, and move the platform-tools folder in it to your home folder.
2. **A phone with USB debugging on,** plugged in with a USB cable. Search the phone's Settings for "Build number" and tap it
   seven times, then turn on USB debugging in Developer options. Tap Allow when the phone asks.

**An iOS Simulator.**

1. **A Mac with Xcode,** Apple's free program that runs the iOS Simulator. Install it from the App Store and open it once.
2. **A simulator that is open.** Run this in a terminal, and wait for its Home Screen:
   `open -a Simulator 2>/dev/null || open -a "Device Hub"`. It opens the app your Xcode has for its simulators.

**A real iPhone.**

1. **A Mac with Xcode,** opened once, with your Apple account in its Settings > Apple Accounts. A free one works.
   An Xcode older than the iOS on your iPhone may not be able to start the app there: update it first if you can.
2. **An iPhone with iOS 17 or later,** connected with its cable and unlocked. Tap Trust when it asks.
3. **A small helper app on it.** Run this in a terminal, once: `npx nthcase-agent@latest setup-ios`. If something is missing, such as
   Developer Mode, it says what to do, one step at a time. With a free Apple account the app lasts 7 days, and you run this again.

Then connect your tool:

```
npx nthcase-agent@latest mcp setup
```

It prints the line or the file for each tool. Add yours, then ask it: *"What is on my phone's screen?"*, or on a simulator,
*"What is on my iPhone's screen?"* If something is still missing, the answer says what to do. Do it and ask again: you do not
have to restart your AI tool.

- **To see what it did:** `npx nthcase-agent@latest mcp log`. The record stays on this computer.
- **To let it look, and not tap or type:** add `--read-only` after `mcp setup`. On an iPhone or a simulator, starting it goes to the
  Home Screen.
- **It sees everything on the screen while it uses it,** names, messages and notifications too, and sends what it
  reads to its own provider. We get nothing, unless you ask it to save a test. While a password field shows dots, your AI tool cannot see what is in
  it. If its letters are shown, it can.
- **On a simulator, Apple's own log on your Mac keeps what is typed, passwords too.** Nothing can turn that off: use a test account.
- **On a real iPhone**, Apple's own log on the iPhone may keep it: use a test account
  there too. The iPhone has to be unlocked and on its cable. Your AI tool never unlocks it, and tells you when the cable is out: connect
  it again and go on. The helper app stays on the iPhone, stopped, when your AI tool lets it go. If the cable is out just then, it
  stops the next time you use it.
- **To stop it,** close the AI tool. It also lets the phone go after five minutes without use.
- **On a simulator, a small helper app is added the first time,** which takes about a minute, once. It is taken off when your AI
  tool lets the simulator go.
- **On an Android phone, it can type only what an English keyboard has.** Type other letters, such as ş or é, on the phone
  yourself. On a simulator it types any letter.
- **Added it with 0.7.0?** It was called `nthcase` then. Remove that one with `claude mcp remove nthcase` or
  `codex mcp remove nthcase`, or take the `nthcase` part out of your tool's file.

More is under *`mcp`, its options and tools*, further down.

## Set up a computer

This is for running NthCase tests on the devices attached to this computer. Start here:

```
npx nthcase-agent@latest doctor
```

The first time, it asks which phones this computer will run tests on: Android, iPhone or both, or none if you only want your
AI tool to use your phone. It does not ask when `connect` has already heard from the farm which phones your workspace tests.
Then it says whether the computer is ready for them and, if it is not, what to do, step by step, with the commands for your
system. Run it again after each step. When everything is ready, its last line is the `connect` command to run.

## The commands

```
npx nthcase-agent@latest devices      # what is attached here, what is not, and what to do about it
npx nthcase-agent@latest doctor       # what this machine NEEDS to run tests, what it has, and what to do
npx nthcase-agent@latest setup-ios    # put your AI tool's helper app on an iPhone; with a team and a bundle id, build WebDriverAgent for runs
npx nthcase-agent@latest upload       # put a build on your BrowserStack account and print the id connect needs
npx nthcase-agent@latest connect      # register this machine with your workspace and keep it updated
npx nthcase-agent@latest capture      # network capture on this machine — OFF until you turn it on (see below)
npx nthcase-agent@latest mcp          # let your own AI tool use the phone or simulator here (see "Use it from your AI tool")
npx nthcase-agent@latest notices      # the third-party licences this program carries (see "Third-party notices")
```

`--help` (or `-h`) shows them on one screen, and `--version` the build version and where the notices are; both exit 0.
`devices` and `doctor` both take `--json` for the same facts, machine-readable, and `--skip android|ios`
to leave a platform alone for that run (it then reports *not asked*, which is a decision rather than a failure).

**Which phones this computer is for** is decided by the first of these that has an answer:

1. `--skip`, for that run alone.
2. Your own choice. `--platforms android|iphone|both` on `doctor` or `connect` makes it, or changes it, and it is kept: one
   word in the file `platforms`, in the agent's state folder (`doctor --why` says where that is), which goes nowhere else.
3. What your workspace tests, when the farm knows it. `connect` hears it and keeps it in the file `workspace-platforms`
   beside the other, so `doctor` and `devices` use it too. It is dropped when the farm no longer says it, or after seven
   days without hearing it.
4. The question, in a terminal. `connect` asks it only after the farm was heard and did not say. A service or a CI job is
   never asked: the phones attached then decide what is needed, and the rest is marked *needed only if you test* it.

A phone this computer is not for is one line on every screen, and nothing it would need is called missing. What your
workspace tests never takes a phone off offer: one of the other kind is still offered while it is attached, and it never
stops `connect`. When it differs from your own choice, your choice stands; `doctor --why` and `--json` say both.

The platform is a **field on a device**, never a verb: there is no `ios-devices`, no required
`--platform`. Android comes from `adb`; iOS comes from `go-ios` talking to usbmuxd.

## Which machine serves what

| This machine | Android phones on a USB cable | Android emulators running on it | iPhones |
|---|---|---|---|
| macOS | yes | yes | yes — WebDriverAgent is built with Xcode (`setup-ios`, with your team id and bundle id) |
| Linux | yes | yes | no: iPhones need a Mac, and each command says so in one line |
| Windows | yes | yes | no: iPhones need a Mac, and each command says so in one line |

Android needs the same things everywhere: adb, Appium 2 with its `uiautomator2` driver, Node.js to run Appium, the
Android SDK named by `ANDROID_HOME`, and Java named by `JAVA_HOME`. The agent installs none of them — it is your
machine — and `doctor` checks each one and gives the command for the system it runs on.

**adb does not have to be on your `PATH`.** The agent looks on `PATH` first, then in the SDK that `ANDROID_HOME` or
`ANDROID_SDK_ROOT` names, then where Android Studio puts the SDK: `%LOCALAPPDATA%\Android\Sdk` on Windows (read from
`LOCALAPPDATA`), `~/Library/Android/sdk` on macOS, `~/Android/Sdk` on Linux. Last, it looks where the ways to install adb
alone put it (*Use it from your AI tool*, above): Homebrew's folders, winget's, and `platform-tools` in your home folder.

### Android on Windows

1. Install Android Studio from https://developer.android.com/studio, open it once, and let it install the SDK. Start
   an emulator from its Device Manager, or plug in a phone with USB debugging on (some phones need their maker's USB
   driver on Windows).
2. Install Node.js (`winget install OpenJS.NodeJS.LTS`), then, in a new terminal, Appium and its Android driver:
   `npm i -g appium` and `appium driver install uiautomator2`.
3. Point Appium at the SDK and at Android Studio's own Java, then open a new terminal so they are read:
   `setx ANDROID_HOME "%LOCALAPPDATA%\Android\Sdk"` and `setx JAVA_HOME "C:\Program Files\Android\Android Studio\jbr"`.
4. Start Appium in that terminal on this computer's own address, `appium --address 127.0.0.1`, and in another one run
   `npx nthcase-agent@latest doctor --appium http://127.0.0.1:4723`. It says what is left to do, in order. Then `connect`, as below, which asks for the token.

### `devices` — what is attached

It reports what devices are attached to this host — and when it cannot find out, it says so instead of reporting an empty
list.

> **An empty list is a true answer. Not having asked is not.**

The inventory, and the three outcomes below are its whole vocabulary. Exit 0 when at least one probe
established the truth; **zero devices attached is a success**. The last column is each phone's id, which `mcp --device` takes.

### `doctor` — what this machine is missing

**What you see:** one line per platform, ready or not; then numbered steps in the order to do them, each with its reason
and the commands for your system; then what else is worth a look; and, when nothing is left, the `connect` line to run.
`--why` prints every check instead, each with its reason and **what it did not establish**. `--json` carries all of it.

**When another account on the computer holds something the agent needs**, adb's Android phones for one, the step says how to
see which account it is. If it is yours, stop it there; if it is somebody else's, ask them. Stopping it from your own account
is the last thing it names, with what that ends. A phone on the cable answers only one adb at a time, so a second adb of
your own would not reach it.

The checks are every requirement a run on this machine depends on, in this order: **unusable devices** (the
phones it saw and cannot use, and why), **devices left out** (the ones it saw and does not offer because they are
not on this machine's USB cable — see `connect`, below), **adb** and the **adb server** (and whose it is), **Appium**, the **Appium endpoint** you
give it, the **Appium log level** (said, not read: Appium tells no client its level), **Appium driver uiautomator2**, **Node.js**, the **Android SDK** and **Java** (each with the command for this
system), **Appium driver xcuitest**, the **Xcode command-line tools**, **iOS
Developer Mode**, the **iOS signing identity**, the **iOS provisioning profile**, the **iOS WebDriverAgent
project** and the **iOS WebDriverAgent port** — and last, one **live view** line per phone (*Watching a run on
your phone*, below). Each is reported in one of six states. After them `--why` says whether network capture is on, which phones are set up for it, and when its
certificate authority ends. One line says whether your AI tool can drive a phone here, and what to do if it cannot (*Use it
from your AI tool*, above); it comes first when nothing shows that this computer is for test runs, and never counts against a run. `doctor` **installs nothing**: it reads facts that are already true and reports
the ones it could not. It may start adb, and it remembers which phones you test.

```
npx nthcase-agent@latest doctor --appium http://127.0.0.1:4723 \
  --ios-wda-bundle-id com.example.WebDriverAgentRunner --ios-team-id ABCDE12345
```

`--appium` is the endpoint it probes. Without it, or `NTH_AGENT_APPIUM`, it looks on `http://127.0.0.1:4723`, where Appium
listens unless you tell it otherwise, says that it looked there, and tries no other address. The two iOS flags are what a **real device**
needs: the bundle id it looks for a provisioning profile for, and the team that profile must belong to.
**Your team id is not the code in your certificate's name**: a certificate reads
`Apple Development: you@example.com (XXXXXXXXXX)` and those ten characters are the *certificate's*. Run
`doctor` without `--ios-team-id` and it reads the real one off your own provisioning profiles and tells
you what it is.

`--no-color` switches colour off; so does setting `NO_COLOR` (its presence, not its value, per no-color.org), and the
flag wins over the variable.

`✓` is ready, `✗` stops runs, `!` needs a look, `·` is not needed here, and `→` is what to do.
`devices`, `doctor` and `connect` speak the same way. Colour is used
only on a terminal: never into a pipe or a file, never with `--json`, `--no-color`, `NO_COLOR` or `TERM=dumb`. The marks
become `ok`, `!!`, `xx`, `--` and `->` on a dumb terminal, or when `LC_ALL`, `LC_CTYPE` or `LANG` (the first one set)
names a character set other than UTF-8.

### `setup-ios` — the one-time build

Driving a real iPhone means Appium building and **signing** WebDriverAgent on this machine first, and the
identity that does it belongs to *this* machine. This does that build, with the `xcodebuild` flags Appium
does not pass.

```
npx nthcase-agent@latest setup-ios --ios-team-id ABCDE12345 --ios-wda-bundle-id com.example.WebDriverAgentRunner
```

It **states what it will do** — the project, the target, the phone, the team, and that **Apple will
register that phone** against your developer account — **prints the exact command** so you can run it
yourself instead, and **waits for you to type yes**. On failure it shows `xcodebuild`'s own error, never
an exit code. `--udid` picks the phone when more than one is attached; `--yes` answers in advance.

It builds Appium's own WebDriverAgent project, found in Appium's usual home (honouring `APPIUM_HOME` if
you have moved it) — `--wda-project` points it at yours instead, and if the search finds nothing it lists
where it looked. The signing identity is `--ios-signing-id`; unset, it is **`Apple Development`** — the
name a free Personal Team's certificate carries, and Appium's own default. The build lands under your
user config directory unless `--derived-data-path` says otherwise.

**Without a team and a bundle id,** here or in the environment, it sets up an iPhone for your AI tool instead:

```
npx nthcase-agent@latest setup-ios
```

It puts a small helper app on the iPhone, which needs iOS 17 or later. The app is built on your Mac with your Xcode, from
source this package carries, and signed by your own Apple team. If something is missing, it says what to do, one step at a
time. Before it builds anything it says what it will do and waits for your yes. A free Apple account works; the app then lasts
7 days, and you run this again. The app stays on the iPhone and runs only while it is used. To take it off:

```
npx nthcase-agent@latest setup-ios --remove
```

Then ask your AI tool: *"What is on my iPhone's screen?"*

### `upload` — put a build where BrowserStack can run it

```sh
npx nthcase-agent@latest upload --file ./app/build/outputs/apk/release/app-release.apk
```

It needs your BrowserStack credentials and **nothing else** — no farm, no workspace token — because you must be
able to get a build id *before* `connect` will start, and `connect` refuses to start without one. Set them the
way *Your own BrowserStack devices* below does: the username is not a secret, the access key is, and the agent asks for
the key rather than leaving it in your shell's history.

**`--file` and `--url` are two different operations, and the difference is which machine fetches.**

| flag | who reads the build | use it when |
|---|---|---|
| `--file PATH` | **this agent**, from your disk | the build is on this machine — which is every pre-release build behind a NAT or a VPN |
| `--url URL` | **BrowserStack**, from their network | the build is genuinely published on the public internet |

`--url` is the older of the two and the assumption inside it is worth saying out loud: the address is resolved
*from BrowserStack's data centre*, so a build served by a local HTTP server on your own laptop works perfectly in
your browser and fails here. `--file` exists because the agent is already on your side of that line — which is
the whole reason it runs on your machine.

Exactly one of the two. Passing neither is not "upload nothing": the agent says which one is missing.

**Four things are checked before the transfer starts**, so a mistake costs a second instead of the upload: the
path exists, it is a file rather than a directory, it is a shape BrowserStack accepts (`.apk`, `.aab`, `.xapk`,
`.ipa`), and it is inside their 1 GB limit. The last two are *their* rules copied here; if a refusal looks wrong,
the message says so rather than blaming your file.

`--custom-id NAME` is optional and gives the build your own name — usable in `--browserstack-app` instead of the
hash, and repointed at the new build each time you upload with the same one.

The output is the id **and the command to use it with**, because an id nobody knows what to do with is half a
fix. Uploaded builds are deleted by BrowserStack after 30 days.

### `connect` — join a workspace

The standing process: register, then heartbeat. With `--appium` your usable devices are offered for real
runs and driven through an outbound tunnel this agent dials itself — nothing dials in to you.

```
npx nthcase-agent@latest connect --appium http://127.0.0.1:4723 \
  --ios-team-id ABCDE12345 --ios-wda-bundle-id com.example.WebDriverAgentRunner
```

**It asks for the token.** Create an agent token in NthCase, under Settings → Agent tokens. `connect` asks for it in the
terminal, says what it is asking for, and does not show what you type. It is used for that run and not saved.

A service has no terminal to ask at: give it the token as the environment variable `NTH_AGENT_TOKEN`, from your service
manager's own place for secrets.

**TWO EXPOSURES, and they are different.** `--token` exists for the odd machine whose scripting cannot
carry an environment, but it puts the value in `argv`, visible to every process on this machine (`ps`)
for as long as the agent runs; and typing `NTH_AGENT_TOKEN=…` inline writes it verbatim into your shell's
HISTORY FILE, which outlives the process, the terminal and the reboot. The second is longer-lived, so
*"prefer the variable"* on its own would be poor advice — hence the question, which is neither. The
token is never written to disk or into any output either way.

At the start it says, in a few lines, which phones it offers, what is left out and why, and how to stop. `--verbose` adds
the node's id, each platform's count and the raw errors.

`--farm` is optional: without it, or `NTH_AGENT_FARM`, the agent connects to `https://farm.nthcase.com`. A farm you name must be `https://` unless it is exactly `localhost` (in lower case) or a loopback address such as
`127.0.0.1`, and a plain-`http` farm is never reached through a proxy, nor sent anything when another account on this machine runs it. Without the two iOS flags your
iPhones are reported as **attached and not offered**, with the reason — a phone we cannot sign for is a
phone we will not pretend we can drive.

**Only phones on this machine's USB cable are offered — and the Android emulators running on it.** An emulator
running here is your own virtual device on your own desk, so it is offered like a phone on the cable: `devices` shows
it as an `Android emulator`, by its virtual device's name, once the system says your account holds its two ports. adb names it `emulator-5554` (its console port on this
machine), and only an adb server on this machine's `127.0.0.1`, run by you, is ever asked. A phone that adb or the Apple
device daemon reaches over Wi-Fi or the network (`adb connect`, wireless debugging, an iPhone shown on Wi-Fi) is left
out, also while it is asleep: `connect` names each one once, with how it is reached, `devices` and `doctor` list them, and the farm is not
told about them at all. To offer them too, say so:

```
npx nthcase-agent@latest connect … --offer-uncabled-devices
```

`devices` and `doctor` take the same flag, to show what it would offer.

**One `connect` at a time on this machine, for your account.** A second one refuses to start and says to stop the
first: two would offer the same phones under two identities, and one run's capture could record another's. Joining
a second workspace means stopping the first `connect` before you start the next. And a phone one `connect` offers is not offered by another on this machine, whatever its account or HOME.

**Only programs your account runs.** `--appium` is an address on this machine (`127.0.0.1` or `localhost`). Before
the agent sends a run there, it asks the system which account runs the program listening on that port — the same
question the capture proxy asks (*On a machine other people log into*, below) — and it asks the same of adb's
server and of each phone's screen server. A program another account runs, or one whose account the system will not
name, is not used, and `connect` and `doctor` say so; root's is used on Linux and Windows, since root can already read everything of
yours (not on a Mac, where root's launchd makes the socket any account's own agent asks for). The temporary forward to a phone's WebDriverAgent listens on this machine's loopback only, and lets in only
this agent; the port declared for an iPhone's WebDriverAgent, and an emulator's two ports, are asked the same question. On the phone, that port must answer as the WebDriverAgent build you declared (`--ios-wda-bundle-id`), or not at all: before it is declared, before each session and once the session has started. Anything else is not used, and `connect` says what answered.

**Start Appium on this computer's own address: `appium --address 127.0.0.1`.** Appium asks a client for nothing, and
started without `--address` it can listen on every address this computer has. Then anything on your network that reaches
it drives your phones directly, and none of the limits below applies, because those are checks on what passes through
the agent. `doctor` and `connect` read, from the system's own table of listening sockets, where the program on your
`--appium` port listens, and say so when it is anywhere but this computer's loopback; nothing is sent to find out. It is
said, not refused: the agent still drives that Appium.

## What the farm can ask of this machine, and no more

`connect` keeps one connection to the farm open, and the farm sends requests down it. This is all they can do.

**Inside a session, the farm drives the phone.** A run starts an Appium session on a phone you offer and then sends
that session's commands: taps, swipes and typing, the screen's page source, screenshots, the phone's own log, sensor
and location changes, and installing and removing the build under test. They act on the phone and the app on it. A
request that names no session reaches your Appium only as `GET /status`; a request for a session this agent did not
start is refused, and so is one whose path could point anywhere but your `--appium` address.

**A session starts only from a list.** A session-create reaches your Appium only when:

- every capability in it is on the agent's allow-list (`internal/allowed/allowed.go`), which says why each one is
  there. Anything else — a capability the farm starts sending later, another driver, a value of the wrong kind — is
  refused until it is added to that list on purpose;
- the phone it names (`appium:udid`), in every set of capabilities Appium could start it from, is one this agent offers
  right now. A phone you left out with `--skip`, a phone on Wi-Fi or an emulator it does not offer, and a create that
  names no phone (Appium would pick one itself) are refused, and so is a capability named both in a set and inside its `appium:options`;
- the build it installs, if it names one (`app`), is an `https` address on the farm's own host — the one `connect` connects to
  (`--farm`, or `https://farm.nthcase.com`). A path on this machine, another host or plain `http` is refused, and so is such a build installed later
  in the session.

**What the farm can never ask.** Whatever a later farm sends, the agent refuses:

- a capability that names a program, a path or an address on this computer: `appium:chromedriverExecutable`,
  `appium:chromedriverExecutableDir`, `appium:webDriverAgentUrl`, `appium:derivedDataPath`, `appium:prebuiltWDAPath`,
  `appium:keychainPath` and `appium:keychainPassword`;
- inside a session, whatever runs a program, or reads or writes files, on this computer rather than on the phone:
  `execute_driver`, `mobile: shell`, an emulator's console (`mobile: execEmuConsoleCommand`, and a line break in what `mobile: sendSms`, `sensorSet` and their like write to it), screen and audio
  recordings and screen streams that Appium makes or uploads from this computer (XCTest's own among them), `xctrace`, XCTest bundles run from
  here, `mobile: simctl`, an app's strings read from a file here, a certificate served from here, and Appium's own server log; and, whatever their arguments, `mobile: startActivity`, `mobile: broadcast` and `mobile: deepLink`, which start an activity, send a broadcast or open an address on the phone, and which the farm's runner never sends;
- registering a phone with your Apple developer team (`appium:allowProvisioningDeviceRegistration`). That is the yes
  `npx nthcase-agent@latest setup-ios --ios-team-id TEAM --ios-wda-bundle-id ID` asks you for, at this machine;
- a live view of anything but a phone's own screen server, at the address this machine reserved for it; and a live view ends when the session on its phone ends.

Each refusal is a sentence in your terminal and an error the farm gets back, and nothing is sent to Appium. A redirect
from BrowserStack's hub is not followed. An answer too large for one message to your workspace is answered with an
error rather than relayed, and nothing the farm sends is printed with terminal control characters in it.

**Do not start Appium with `--relaxed-security` or `--allow-insecure` for this agent.** They switch on Appium features
that run commands on this computer — `mobile: shell`, `execute_driver`, an emulator's console, fetching a chromedriver.
The agent refuses the ones it knows by name; started without those flags, Appium refuses all of them itself, including
any a newer driver or plugin adds, so the second lock does not depend on this agent knowing their names. A web-view run
then uses a chromedriver your Appium already has.

**What the agent tells the farm about this machine**, with every heartbeat:

- the machine's host name — on a Mac, often a person's name;
- each phone it finds: its name, model, maker, OS version and serial or UDID, whether it is offered and, if not, why;
- for each Android phone, whether its screen lock needs a code: yes, no, or not known. Never the code, which the agent
  does not ask for and cannot read;
- the Apple team id, WebDriverAgent bundle id and signing identity you declared, the WebDriverAgent port it chose for
  each iPhone and the live-view port for each phone;
- your Appium's local address (`--appium`);
- what `doctor` found about each phone, as check names and states, never its text;
- whether network capture is on here, and which phones are set up for it;
- this agent's version.

Beyond that, what leaves this machine for the farm is only what it asks for: your Appium's answers to a session's
commands, a phone's live view, and a capture run's masked recording when the farm asks for that run's file. Your
BrowserStack key is never sent to us.

**Network capture records a phone's traffic, and only you can turn it on.** It needs three yeses, each from a person
— this machine, each phone, and the scenario (*Network capture*, below). The farm can start and stop a capture only on a
phone a person set up, that `connect` offers, on a machine where a person turned capture on. While a capture run lasts, every app's traffic on
that phone goes through a proxy on this machine; what is recorded is masked here, and stays here until the farm asks
for that run's file.

## Your own BrowserStack devices

**A walking skeleton, and it is honest about being one.** With both halves supplied, `connect` replays the
drive tunnel against BrowserStack's hub instead of your local Appium:

```sh
export NTH_AGENT_BROWSERSTACK_USER=<your BrowserStack username>
npx nthcase-agent@latest connect
```

**It asks for the access key**, in the terminal, and does not show what you type. The username is not a secret and is set
the ordinary way; the key is not.

**Your key never leaves this machine, and that is architectural rather than careful.** The platform drives
this agent by sending a method, a path, a body and a content type — it cannot set a header and it has no field
that could carry a credential. The key is read here, merged into the one session-creation request this agent
sends to BrowserStack, and never written to disk, never printed, and never sent to us. BrowserStack's answers
reach your run through us, so the agent does not count on them leaving the key out: before it relays any answer
from BrowserStack, it replaces the key wherever it appears — as written, escaped, percent-encoded, in hex or in
base64 — with `«redacted»`. Prefer the environment variable over `--browserstack-key` for the same reason as the
token: arguments are visible to every process on this machine (`ps`), an environment variable is not — and prefer
the question above to either, because an inline `export` writes the key verbatim into your shell's HISTORY FILE,
which outlives the process, the terminal and the reboot. *"Prefer the variable"* on its own would be poor advice.

**A build is required, and this is not our rule.** BrowserStack runs *its* devices: there is no adb, nothing for
us to install, and a session cannot start without an `app` capability naming a build already in their storage.
Ask the agent to put one there — `upload` above — then give `connect` the id it returns:

```sh
npx nthcase-agent@latest upload --file ./path/to/app.apk
export NTH_AGENT_BROWSERSTACK_APP=bs://<the id it printed>
```

If you set the credentials and no app, `connect` stops before any session is attempted. That is deliberate: the
hub's own refusal for a missing build says *"Platform and Browser not valid."*, which sends you to check two
things that are fine and never mentions the build.

**With neither credential set, nothing changes** — the agent drives your local Appium exactly as before, and the
app is not required or read. With only one credential set, `connect` stops and says so, because guessing either
way would hide the same typo.

**Name the devices you want offered.** One `--browserstack-device` per device, as `"Name|OsVersion"`:

```sh
npx nthcase-agent@latest connect \
  --browserstack-device "Google Pixel 9|15.0" \
  --browserstack-device "Samsung Galaxy S23|13.0"
```

Each becomes a leasable row on the platform, exactly like a phone plugged into your machine. They are checked
against your account's own device list when the agent starts — free, no session, no device-minute — and a device
your account does not offer stops the agent with a list of the ones it does.

**You name them; we do not publish your catalogue.** An account offers around a hundred devices and you use a
handful. A Devices screen with a hundred rows on it is a worse product than one with your three, so the choice is
yours rather than automatic. Nothing technical prevents publishing all of them.

**No local Appium is needed for this.** If every device you want is on BrowserStack, `connect` needs no
`--appium` and no phone plugged in: the agent registers, opens its tunnel, and publishes your cloud rows. The
local-Appium prerequisite still applies, unchanged, to devices attached to *your* machine — it exists because we
will not install software on hardware we do not own, and on the BrowserStack path nothing is installed anywhere.

**A machine can do both.** A phone on your desk and two cloud devices from one agent: three rows, and neither
path weakens the other. Every session is routed to where its device is — a phone's to the local Appium, a cloud
device's to BrowserStack's hub — decided from the device the lease named, never from which flags the agent was
started with, and a session for a phone on your desk is never sent to anybody's hub. (This sentence was not true
until 2026-09-02: with credentials configured, every session went to the hub and a local one was refused there.)

## Watching a run on your phone — live view

A person watching a run on one of your phones sees its screen as the run happens. The picture is Appium's own screen
server for that phone — the UiAutomator2 driver's on Android, the XCUITest driver's on an iPhone — on a port this
machine keeps for that phone alone, on its loopback address, and the agent carries it through the connection it has
already opened to your workspace: nothing dials in to you.

`npx nthcase-agent@latest devices` prints a `live view:` line under each usable phone on a computer that is set up
for runs, and `npx nthcase-agent@latest doctor` a **live view** line per phone: *yes*, with the port it is on, or *no*, with
why and what to do. A phone can be shown when Appium's driver for it is installed here — for an iPhone, XCUITest 8.1.0 or later, the first release that forwards a real iPhone's
screen server to this machine — and a port is free for it. **Live view never stops a run**: a phone that cannot be
shown is still driven.

## Network capture — off until you turn it on

A capture run records your test app's network traffic, so each request and response appears on the run's Network
tab. **It is off.** It needs three yeses, each from a person: this machine (`npx nthcase-agent@latest capture enable`, which explains
all of this first and asks you to type `ENABLE`), each phone (`npx nthcase-agent@latest capture setup`), and the scenario, which asks
for capture. Android phones only, with the agent on macOS, Linux or Windows.

```
npx nthcase-agent@latest capture enable          # explains what capture does, asks you to type ENABLE, then makes this machine's CA
npx nthcase-agent@latest capture setup [SERIAL]  # copies the CA's certificate to a test phone, says how to install it, checks it
npx nthcase-agent@latest capture disable         # hands every phone back, deletes the CA's key and every capture file here
```

**The whole phone's traffic goes through this machine — use a test phone.** For the length of a capture run the
phone's proxy setting points at this machine, over the USB cable (`adb reverse`), so every app on the phone that uses
that setting — not only the one under test — goes through a proxy on this machine and out through this machine's
network. Use a phone kept for testing, not your daily one.

**A capture keeps to the internet.** While capture is on, the proxy refuses to connect to this machine and its local
network: loopback, link-local addresses (the cloud metadata address `169.254.169.254` among them), private and
unique-local ranges, carrier-grade NAT, and every address this machine's own network interfaces carry (a public one too), over IPv4 and IPv6. It judges the address it actually dials, after the
name is resolved, so a name or a redirect that leads there is refused too. A refused request is in the capture with
the reason, and the phone gets the same answer: *"refused: the capture proxy does not connect to this machine or its
local network — to let a capture reach a local backend, restart with npx nthcase-agent@latest connect …
--capture-allow-local-network"*. If your app under test talks to a backend on this machine or your office network,
start `connect` with that flag. While it is on, `connect` says so when it starts and when each capture starts.

**Only debug builds that trust user certificates can be read.** An Android app trusts a certificate a person
installed only when it is built to, which a debug build usually is. In a release build, every host it reaches over
HTTPS is recorded once as not readable and passed through untouched. In a debug build, a host the app pins, or one
whose library trusts only its own certificates, is recorded the same way — *"not readable: this host did not accept
the capture certificate (the app pins it, or its library trusts only its own certificates)"* — and the rest of the
app's traffic is read. Either way the phone's own services keep working.

**Masked here, before anything leaves this machine — and masked again when it reaches us.** The `Authorization`,
`Proxy-Authorization`, `Cookie` and `Set-Cookie` headers; any header, JSON field, form field or query parameter whose
name says it holds a credential (`token`, `password`, `api_key`, `secret`, a signature such as `sig` or `af_sig`, …);
and values shaped like credentials — JWTs, bearer and basic credentials, private keys, published API-key formats —
become `«redacted»`. A form field's or query parameter's value is masked whole, whatever characters it holds, and a
parameter written inside another's value (`?next=/reset?token=…`) is found too. Compressed bodies (gzip, deflate, br,
zstd) are decoded first so that they are masked too. A body this agent cannot decode or read as text is left out
entirely — never sent as it is — and the record says why: that includes protobuf, gRPC, MessagePack, CBOR and other
binary formats, whatever their first bytes look like, and any body with a control character in it. We mask again on
arrival, and both maskers are held to one shared set of test cases.

**What reaches us, and for how long: the masked record, kept with the run for one hour.** A body is kept up to
256 KB, a header up to 16,384 characters and an address up to 4,000, and a run keeps its last 500 requests and says how
many it left out. **Nothing raw is ever kept on this machine**: each request is masked in memory before it is written,
and the masked file waits only until your workspace pulls it, then is deleted — or an hour after the capture stops.

**The agent never sends the CA's key anywhere and keeps it out of backups, and the CA lasts one year.** To read
HTTPS, `capture enable` makes one certificate authority for this machine — RSA 2048, named *NthCase agent CA — (this
machine's name)* — in your user config folder, its key readable by you alone and kept on this machine's own disk (capture is not turned on where that folder is on network storage). It signs a short-lived certificate (two
days, held in memory) for each host a test phone talks to, and nothing else. Only the capture proxy reads the key,
and nothing sends it anywhere. `npx nthcase-agent@latest doctor` says when the CA ends and, from 30 days before, how to renew
it.

**Backups.** The capture folder holds the key and, for an hour at most, capture files, so it is kept out of backups:
on a Mac it carries Time Machine's own exclusion (the one `tmutil addexclusion` sets, set on the folder itself, so
nothing about Time Machine changes), and on Linux it holds a `CACHEDIR.TAG`, which restic, borg, Déjà Dup and
GNU tar (asked to skip caches) leave out. On Windows the folder is under Local AppData (`%LOCALAPPDATA%\nth-agent`), which
does not roam with a profile and which File History leaves out unless you add it, and it holds the same `CACHEDIR.TAG`. A backup made before that, or by a tool that ignores both, may still hold a copy of
the key and of capture files; deleting the folder does not reach that copy. Removing the certificate from every
phone is what ends a copied key's use.

**Turning it all off.** `npx nthcase-agent@latest capture disable` stops every capture, hands every phone back (its proxy setting
cleared, its `adb reverse` removed), deletes the CA's key and certificate and every capture file on this machine, and
prints how to remove the certificate from each phone. Deleting is a file removal: on a disk without encryption a
deleted file's blocks can outlive it, so keep this machine's own disk encryption on (FileVault on a Mac). **On a Samsung it is listed in two places** — *View security certificates →
User* and *User certificates* — remove it in both. A phone that cannot be reached keeps a record on this machine and
is handed back by the next `connect`; until then it has no working internet, and the command that clears it by hand is
printed.

**On a machine other people log into.** On a machine other people log into, the machine's administrator (root) could
send traffic through the capture proxy while a capture runs; a connection from any other account is refused unread.
The proxy listens on this machine's loopback address, which every account here can reach, so before it reads a byte of
a connection it asks the machine's own kernel which account opened it (`/proc/net/tcp` on Linux, the
`net.inet.tcp.pcblist64` list on macOS, and on Windows the TCP table's owning process, then that process's account). A capture, and `capture setup`'s check, start only once that question has
been answered for a connection of this agent's own.

`capture enable` exits 0 once capture is on and 2 when `ENABLE` was not typed (nothing is changed); `capture setup`
exits 0 when the phone passed its check, 1 when the check failed or could not run, and 2 when you stopped it or must
name the phone; `capture disable` exits 1 when anything is left undone, and says what.

nth-agent never signs or re-signs your apps. `setup-ios` has your Xcode sign a helper app with your Apple team, and asks you
first. When you turn on network capture, the agent makes one certificate authority of its own, on this machine, used only to
stand in for the servers the apps on your test phone talk to, so that their HTTPS can be read — and only in apps built to trust it. The agent
never sends its private key anywhere and keeps it out of backups (a backup made before that, or by a tool that ignores
it, may still hold a copy); it lasts one year, and you can remove it any time (npx nthcase-agent@latest capture disable, then
delete the certificate on the phone).

**Read more** about what your workspace shows and keeps of a capture:
[Network capture on your own phone](https://nthcase.com/docs/your-devices#network-capture) and
[Privacy: network capture](https://nthcase.com/privacy#network-capture).

## What this leaves running on your phone, and when it stops

A run leaves **WebDriverAgent** running on the device. That is deliberate on Appium's side and it is why
the next run starts in about a fifth of the time (measured: 6702 ms cold, 1693 ms warm) — and it is why
your phone shows **Automation Running** after the test finishes.

By default `connect` **stops it once nothing has used it for five minutes**, and never while a session is
attached: right before it stops it, it asks once more. Apple's `devicectl`, which comes with Xcode 15 and
later, ends that one app, the WebDriverAgent whose bundle id you declared, and nothing else on the phone.
On iOS 16 and earlier, or without `devicectl`, WebDriverAgent is asked to end itself, and may leave a crash
report on the phone. The agent installs nothing for this. It says at startup which of the two it will do,
so nothing it does later is news.

- `--keep-wda-warm` — leave it running. The banner stays; the next run stays fast.
- `--wda-idle-after 30s` — change the window.

How it knows nothing is using it: WebDriverAgent's own `GET /status` carries
`sessionId = activeSession.identifier ?: null`, so a null is the runner saying, about itself, that nothing
is driving it. A port that does not answer means there is nothing to stop; **a question that could not be
answered stops nothing at all**.

## Three outcomes, carried in the type

Each platform probe returns exactly one of:

| Outcome | Means | Carries |
|---|---|---|
| `answered` | the probe ran and established the truth | the devices it can offer **and** the ones it saw and cannot offer — either list may be empty, and empty here is a real answer |
| `could_not_ask` | the probe ran and failed — tool missing, daemon unreachable, timeout, non-zero exit | a **reason** (what happened) and a **remedy** (what you do about it). This is not an empty inventory; it is the absence of an answer |
| `not_asked` | the probe is switched off on this host | nothing at all — a disabled probe is not a faulty one |

Two rules the types enforce rather than document:

- A device the agent **cannot offer can never become an offerable one**: they are different Go types,
  and the constructor for an answer takes only the offerable list, so the compiler refuses the swap.
- A device's state is the platform's **own word, verbatim** (`unauthorized`, `offline`,
  `no permissions`, …) — not an enum. A state a future `adb` or `go-ios` prints survives the trip and
  is shown to you, never flattened into "other".

## Exit codes

- `0` — at least one probe established the truth. **Zero devices attached is a success.**
- `1` — no probe could answer. That is not the same as "nothing is attached".
- `2` — the command line was not understood.

## Every input, and which wins

Wherever a flag and a variable name the same thing, **the flag wins and the variable is the fallback** —
every pairing below is read exactly that way, once, at startup. Nothing else is read from the
environment. (The binaries the doctor looks for — `adb`, `appium`, `node`, `java`, `xcodebuild` — are found on `PATH`,
which is your shell's mechanism rather than this agent's variable; adb is also looked for in the Android SDK that
`ANDROID_HOME`, `ANDROID_SDK_ROOT` or Android Studio's folder under `LOCALAPPDATA` holds, and `doctor` reads
`JAVA_HOME`, the variables Appium's Android driver reads. adb's own `ADB_SERVER_SOCKET`,
`ANDROID_ADB_SERVER_ADDRESS` and `ANDROID_ADB_SERVER_PORT`, which adb reads anyway, are read only to find the server
they name and ask who runs it; one that points adb off this machine's `127.0.0.1` means adb is not used.)

| Flag | Environment fallback | Commands | What it is |
|---|---|---|---|
| `--json` | — | devices, doctor, mcp log | the same facts, machine-readable |
| `--platforms PHONES` | — | doctor, connect | which phones this computer is for: `android`, `iphone` or `both` (iPhones need a Mac); kept until you change it, and it wins over what your workspace tests |
| `--skip PLATFORM` | — | devices, doctor, connect | leave a platform alone for this run (repeatable; `android`, `ios`) — it reports *not asked*, and wins over `--platforms` |
| `--offer-uncabled-devices` | — | devices, doctor, connect, mcp | offer phones reached over Wi-Fi or the network too; without it only phones on this machine's USB cable, and the emulators running on it, are offered |
| `--appium URL` | `NTH_AGENT_APPIUM` | doctor, connect | the local Appium endpoint, on this machine — probed, or offered for runs; `doctor` without it looks on `http://127.0.0.1:4723`, `connect` uses none; used only when your account runs it |
| `--why` | — | doctor | print every check, with its reason and what it did not establish |
| `--no-color` | `NO_COLOR` (presence, not value) | devices, doctor, connect, mcp | plain output; the flag wins over the variable |
| `--verbose` | — | connect | the start's details, and under each problem the error as the system or the farm gave it, dim |
| `--ios-team-id TEAM` | `NTH_AGENT_IOS_TEAM_ID` | doctor, setup-ios, connect | your Apple Developer team id — a free Personal Team works |
| `--ios-wda-bundle-id ID` | `NTH_AGENT_IOS_WDA_BUNDLE_ID` | doctor, setup-ios, connect | the WebDriverAgent bundle id registered to that team |
| `--ios-signing-id NAME` | `NTH_AGENT_IOS_SIGNING_ID` | setup-ios, connect | the signing identity; unset, **`Apple Development`** |
| `--udid UDID` | — | setup-ios | pick the phone when more than one is attached |
| `--wda-project PATH` | — (the search honours `APPIUM_HOME`) | setup-ios | the `WebDriverAgent.xcodeproj` to build, instead of searching Appium's home |
| `--derived-data-path PATH` | — | setup-ios | where the build lands; unset, a directory under your user config dir |
| `--yes` | — | setup-ios | answer the plan's question in advance |
| `--remove` | — | setup-ios | take the AI tool's helper app off the iPhone |
| `--farm URL` | `NTH_AGENT_FARM` | connect | optional: the farm's base URL, `https://farm.nthcase.com` when neither is given — `https://` required unless exactly `localhost` or a loopback address |
| `--token TOKEN` | `NTH_AGENT_TOKEN` — **or let `connect` ask** | connect | the workspace agent token; the flag puts it in `ps`, an inline `export` puts it in your history file — see `connect` above |
| `--keep-wda-warm` | — | connect | leave WebDriverAgent running after a run instead of stopping it when idle |
| `--wda-idle-after DUR` | — | connect | the idle window before it is stopped (default five minutes); ignored with `--keep-wda-warm` |
| `--capture-allow-local-network` | — | connect | let a capture reach this machine and its local network; without it the capture proxy refuses them, and with it `connect` says so on screen |
| `--read-only` | — | mcp | your AI tool may look at the phone and not touch it |
| `--allow-app-changes` | — | mcp | your AI tool may also install, uninstall and clear apps |
| `--device ID` | — | mcp | only this phone, by the id `devices` shows; repeatable |
| `--browserstack-user NAME` | `NTH_AGENT_BROWSERSTACK_USER` | connect, upload | your BrowserStack username — see *Your own BrowserStack devices* below |
| `--browserstack-key KEY` | `NTH_AGENT_BROWSERSTACK_KEY` — **or let the agent ask** | connect, upload | your BrowserStack access key; the same two exposures as the token, and the same question |
| `--browserstack-app ID` | `NTH_AGENT_BROWSERSTACK_APP` | connect | the build to run — a `bs://…` id or a `custom_id`; **required** whenever the two above are set |
| `--browserstack-device SPEC` | `NTH_AGENT_BROWSERSTACK_DEVICE` | connect | a device to offer, `"Name\|OsVersion"`; **repeatable**, checked against your account's list at startup |

## Every option, in full

What each option does, and why. *Every input, and which wins* is the same list as a table.

### Options more than one command takes

```text
flags (both commands):
  --skip PLATFORM   do not ask about this platform on this machine (repeatable, comma-ok: android, ios).
                    The platform reports "not asked" — a deliberate decision, not a failure.
  --offer-uncabled-devices   offer phones reached over Wi-Fi or the network too (devices, doctor, connect).
                    Without it, only phones on this machine's USB cable, and the Android emulators
                    running on this machine, are offered.
```

### `connect`, its options

```text
connect flags:
  --farm URL      optional: the farm's base URL (or NTH_AGENT_FARM); with neither, https://farm.nthcase.com.
                  Must be https:// — plain http would send your workspace token in cleartext; http is
                  allowed only for exactly localhost or a loopback address, and never through a proxy.
  --appium URL    the LOCAL Appium endpoint next to your devices (or NTH_AGENT_APPIUM). With it, your
                  usable devices are registered for real runs and driven through an outbound tunnel.
                  A PREREQUISITE, AND IT STAYS ONE (decided 2026-08-23): you install Appium and start
                  it yourself, on this computer's own address only: appium --address 127.0.0.1. We do
                  not put software we do not own on hardware we do not own — so the agent reports what
                  is missing instead. Run 'npx nthcase-agent@latest doctor' to see exactly what this machine needs.
                  Without this flag the agent reports device health only.
  --token TOKEN   the workspace agent token (or NTH_AGENT_TOKEN). TWO EXPOSURES, and they are different:
                  passing --token puts the value in argv, visible to every process on this machine
                  (ps) for as long as the agent runs; typing NTH_AGENT_TOKEN=... inline before the
                  command writes it verbatim into your shell's HISTORY FILE, which outlives the
                  process, the terminal and the reboot. The second is longer-lived, so "prefer the
                  variable" on its own would be poor advice. Give it neither way and connect avoids both: in a
                  terminal it asks, and says on screen what it is asking for so it cannot be
                  mistaken for your machine's login password. What you type is not shown.
                  The token is never written to disk or into any output.
```

### BrowserStack

```text
BrowserStack — YOUR account, and the key never leaves this machine:
  --browserstack-user NAME   your BrowserStack username (or NTH_AGENT_BROWSERSTACK_USER).
  --browserstack-device SPEC  a device to offer, as "Name|OsVersion" — e.g. "Google Pixel 9|15.0" (or
                             NTH_AGENT_BROWSERSTACK_DEVICE). REPEATABLE: pass it once per device. Checked
                             against your account's own device list at startup, which costs nothing and
                             starts no session; a device your account does not offer is refused here,
                             naming the ones it does. You name them rather than us publishing your whole
                             catalogue: an account offers around a hundred devices and a Devices screen
                             of a hundred rows is worse than one with the handful you use.
  --browserstack-app ID      the build to run: a bs://… id from an upload, or a custom_id you gave one
                             (or NTH_AGENT_BROWSERSTACK_APP). REQUIRED whenever the two above are set —
                             BrowserStack runs its own devices, so the build must already be in their
                             storage; there is no adb and nothing for us to install. Not a secret.
  --browserstack-key KEY     your BrowserStack access key (or NTH_AGENT_BROWSERSTACK_KEY). TWO EXPOSURES,
                             and they are different: passing --browserstack-key puts the value in
                             argv, visible to every process on this machine (ps) for as long as the
                             agent runs; typing NTH_AGENT_BROWSERSTACK_KEY=... inline before the command
                             writes it verbatim into your shell's HISTORY FILE, which outlives the
                             process, the terminal and the reboot. The second is longer-lived, so
                             "prefer the variable" on its own would be poor advice.
                             Give only the user name and connect and upload avoid both: in a terminal
                             they ask for the key, and say on screen what they are asking for so it
                             cannot be mistaken for your machine's login password. What you type is
                             not shown.
                             The key is read here, merged into the session request this agent sends,
                             and never written to disk, never narrated, and never sent to the
                             platform — the platform supplies only a method, a path, a body and a
                             content type, so there is nowhere for it to go.
                             With BOTH set, the drive tunnel replays against BrowserStack's hub
                             instead of your local Appium. With neither, nothing changes. The devices
                             offered are the ones you name with --browserstack-device, above.
```

### Real iPhones

```text
iOS real devices — THE SIGNATURE BELONGS TO THIS MACHINE:
  --ios-team-id TEAM          your Apple Developer Team id (or NTH_AGENT_IOS_TEAM_ID). A free Personal
                              Team works.
  --ios-wda-bundle-id ID      the WebDriverAgent bundle id registered to that team (or
                              NTH_AGENT_IOS_WDA_BUNDLE_ID), e.g. com.example.WebDriverAgentRunner.
  --ios-signing-id NAME       the signing identity name (or NTH_AGENT_IOS_SIGNING_ID). Defaults to
                              "Apple Development", which is what a Personal Team's certificate is called.

  --keep-wda-warm         after a run, WebDriverAgent keeps running on your phone (that is what makes the
                          next run start in about a fifth of the time, and why the phone shows "Automation
                          Running"). By DEFAULT this agent stops it once nothing has used it for five
                          minutes — never while a session is attached. Pass this to keep it up instead.
  --wda-idle-after DUR    change that window (e.g. 30s, 2m). Ignored with --keep-wda-warm.

  Driving a real iPhone means building and SIGNING WebDriverAgent on THIS machine, and the identity
  that does it belongs to this machine — not to the platform, which holds only its own. Declare both
  the team and the bundle id and your iPhones are offered for runs; declare neither and they are
  reported as attached and NOT offered, with the reason, instead of being offered as phones nothing
  can drive. Run 'npx nthcase-agent@latest doctor --ios-wda-bundle-id ID' to see whether the provisioning
  profile that build needs is in place.
```

These options are for `connect`, `doctor` and `setup-ios`. An AI tool needs none of them: `setup-ios` alone gets an iPhone ready for it.

### `setup-ios`, its options

```text
setup-ios — the one-time build, so you do not have to assemble it from a log:
  npx nthcase-agent@latest setup-ios --ios-team-id TEAM --ios-wda-bundle-id ID [--udid UDID]

  It builds Appium's OWN WebDriverAgent project for one attached iPhone with your team, using the
  xcodebuild flags Appium does not pass. It states exactly what it will do — including that Apple
  will REGISTER THAT PHONE against your developer account — prints the full command, and waits for
  you to type yes. Nothing is installed on this machine and nothing outside the build's output
  directory is written. On failure it shows xcodebuild's own error, not an exit code.

  --udid UDID              which phone (only needed when more than one iPhone is attached)
  --wda-project PATH       a WebDriverAgent.xcodeproj elsewhere than Appium's default location
  --derived-data-path PATH where to build (default: beside this agent's own state)
  --yes                    answer the question in advance; without it you are asked

setup-ios without a team and a bundle id — the helper app for your AI tool, on one iPhone:
  npx nthcase-agent@latest setup-ios [--udid UDID] [--yes]
  npx nthcase-agent@latest setup-ios --remove [--udid UDID]

  With more than one iPhone or Apple team it asks which; the team is remembered. NTH_AGENT_IOS_TEAM_ID or
  NTH_AGENT_IOS_WDA_BUNDLE_ID in the environment means the build above, so unset them for this one.
```

### `upload`, its options

```text
upload — how a build gets into your BrowserStack account, so connect has an id to name:
  npx nthcase-agent@latest upload --file ./app/build/outputs/apk/release/app-release.apk

  It needs your BrowserStack credentials and nothing else: no farm, no workspace token. It prints the bs://
  id and the exact command to use it with, because an id nobody knows what to do with is half a fix.

  --file PATH      THIS AGENT reads the bytes and sends them. The build stays on your side of the network —
                   use this for anything not published on the public internet, which is every pre-release
                   build behind a NAT or a VPN. Accepted: .apk, .aab, .xapk, .ipa, up to 1 GB. The path,
                   the shape and the size are checked here, before the upload, so a mistake costs a second
                   rather than the whole transfer.
  --url URL        BROWSERSTACK fetches the address themselves. It must be reachable FROM THEIR NETWORK, not
                   from this machine — a build served by a local HTTP server on your laptop works in your
                   browser and fails here, which is exactly the assumption worth stating out loud.
  --custom-id NAME your own name for the build, echoed back and usable in --browserstack-app instead of the
                   hash. Uploading again with the same one repoints it at the new build, which is what makes
                   repeat runs traceable in their dashboard.

  Exactly one of --file and --url. Neither is not "upload nothing" — the agent says which one is missing.
```

### Network capture

```text
network capture — OFF until you turn it on here, set up each phone, and a scenario asks for it:
  npx nthcase-agent@latest capture enable          says what capture does, asks you to type ENABLE, then makes this machine's CA
  npx nthcase-agent@latest capture setup [SERIAL]  copies the CA's certificate to a test phone, says how to install it, and checks
                                                 that the phone's browser trusts it
  npx nthcase-agent@latest capture disable         hands every phone back, deletes the CA's key and every capture file here
  During a capture run the WHOLE phone's traffic, not only the app's, goes through this machine — use a test phone.
  Only debug builds that trust user certificates can be read. Everything is masked on this machine before it is
  sent, and masked again when it reaches us; we keep what arrives with the run for one hour, and nothing raw is
  ever kept on this machine. The agent never sends the capture CA's key anywhere and keeps it out of backups, though
  a backup made before that, or by a tool that ignores it, may still hold a copy. The CA lasts one year. To turn it
  all off: npx nthcase-agent@latest capture disable, then remove the certificate on the phone (on a Samsung, in both places).

  nth-agent never signs or re-signs your apps. setup-ios has your Xcode sign a helper app with your Apple team, and
  asks you first. When you turn on network capture, the agent makes one certificate authority of its own, on this
  machine, used only to stand in for the servers the apps on your test phone talk to, so that their HTTPS can be read — and only in apps built to
  trust it. The agent never sends its private key anywhere and keeps it out of backups (a backup made before that,
  or by a tool that ignores it, may still hold a copy); it lasts one year, and you can remove it any time
  (npx nthcase-agent@latest capture disable, then delete the certificate on the phone).
```

### `mcp`, its options and tools

```text
npx nthcase-agent@latest mcp setup     what to give each AI tool; the options below, typed here, go into it
npx nthcase-agent@latest mcp log       what the last AI tool did, a line each (--json: every detail)
npx nthcase-agent@latest mcp unlink    unlink this computer from your NthCase workspace, which save_test linked it to
npx nthcase-agent@latest mcp           what the AI tool starts by itself; you never type it

  --read-only           look, and not tap or type: the tools that touch are not in the AI tool's list at all
  --allow-app-changes   add install, uninstall and clear_data, for apps you installed; without it they are not in the list
  --device ID           only this phone, by the id devices shows (repeatable)
  --offer-uncabled-devices   phones reached over Wi-Fi or the network too
```

**Its tools:** `devices`, `elements` (what is on the screen, as short lines), `screen` (a picture), `tap`, `long_press`,
`type`, `scroll`, `press` (back, home, recents, enter, wake), `apps`, `open_app`, `stop_app` and `logs`. There is no shell,
no link opener and no way to a setting but the phone's own screens.

**An Android phone is known to the AI tool by an id of ours**, `android-` and eight
letters or digits. Its serial number is never given to an AI tool. Only a line your app itself wrote to its log is passed on by `logs`,
with `app|` before it. After `--device` you can write the serial that the `devices` command shows you, or that id; what you set up before goes on to
work. An emulator keeps its own name, such as `emulator-5554`.

**On an iOS simulator** the tools are the same. `devices` takes `platform: ios`
and lists the simulators that are open; the AI tool is told to ask for them when you mean an iPhone. `type` takes any letter,
and `install` the `.app` folder Xcode builds for a simulator. iOS has no recents key and no wake, and cannot clear one app's
data: the AI tool is told so, with what to do instead.

**On a real iPhone** they are the same again, after `setup-ios`. `devices` with
`platform: ios` lists it beside the simulators and says which is which. When both are there, the AI tool is told to ask you which
one you mean. What differs:

- **It is known by an id of ours,** `iphone-` and eight letters or digits. Your iPhone's own id is never given to an AI tool. After
  `--device` you can write either.
- **It has to be unlocked, and on its cable.** Nothing here unlocks it. A cable that comes out is a pause: put it back and go on.
- **`logs` reads only an app the AI tool opened,** from that moment on: an iPhone's log can be read only as it is written. Only the
  app's own lines are read, and they stay in memory. iOS writes `<private>` in place of a value the app did not mark as public. It is the
  same with a crash: no other app's crash report is opened.
- **`install`** takes an `.ipa` file or `.app` folder that was signed for this iPhone. A build for a simulator, for the App Store or
  for other iPhones is refused before anything is sent.

**`test_steps`, what it did as a test.** Ask your AI tool: *"Stop the app, open it, do it once
more, then show me the steps as a test."* It shows the steps a test would have, with the numbers `mcp log` has, and what is left out:
what failed, what changed nothing, what is inside a web page, and what a test cannot do, such as pressing Home. A secret is never
in it. It reads only its own session, sends nothing and saves no test. With `--read-only` it is not in the list.

**`save_test`, save it in NthCase.** Ask your AI tool: *"Save this as a test."* This one needs
an NthCase account. The first time, the answer gives a link and a short code: open the link, check that it shows the same code, press
Connect, and ask again.

- **What is sent:** the test's name, the app's package name or bundle id, the steps `test_steps` shows with the text that was typed, and the checks
  you asked for. With each step, and with a check on a number, goes how to find that button or field again: its id, its name, a short text
  near it, or its place. When that is a text the step does not show you, `test_steps` says so before you save. No picture, nothing else
  that was on the screen, nothing about your phone. A password typed as a secret is never sent: the test uses a login saved in your workspace.
- **When:** only while your AI tool calls `save_test`. If nobody does, `mcp` asks NthCase nothing and keeps no account.
- **A test saved from a simulator** runs on NthCase's own build of the app, not on
  the one on your Mac. If the app in NthCase has none yet, upload the `.app` folder Xcode built, zipped. The answer says so once,
  after the first save. After one saved from a real iPhone it asks for the app's `.ipa` file.
- **The link** can save tests in the one workspace you chose, and read the names of its apps and saved logins. It cannot run a test
  or see a result. It is kept in `account.json` in the agent's state folder, which only your account can open.
- **To end it:** `mcp unlink`, or Settings > Connected apps on nthcase.com.
- With `--read-only` this tool is not in the list.

**Which phones:** the ones `connect` would offer, asked again before every action. One phone is used by one thing at a time:
while `connect` offers it, an AI tool is told so and leaves it alone. An AI tool gives it back after five minutes without
using it.

**It never taps a place from memory.** Before each tap the screen is read again. When the element is gone, or cannot be
told from another, nothing is touched and the AI tool is told to look again. When a picture of the screen, compared on the phone
itself, is the same to the last pixel as when it was last read, the status bar aside, that counts as reading it again and saves time.

**Passwords.** What is typed into a password field, or typed as a secret, is never sent back to the AI tool, never written
to the record, and never an argument of a program on this computer. It does go to your AI tool first, since it is the one
that types it: use a test account, or type it on the phone yourself. On a simulator, Apple's own log on your Mac keeps what is
typed, passwords too. On a real iPhone, Apple's own log on the iPhone may keep it. A phone locked behind its code is never unlocked.

**The record** is in the folder `mcp-sessions` of the agent's state folder: one file a session, readable by your account
alone, 5 MB each at most, the newest 20. Those older than 30 days are deleted when the next session begins. It holds what was touched, on which screen, and what you were told; what
was typed into a plain field is in it, a secret is not.

**On Android, plain adb has limits.** Only the characters of an English keyboard can be typed: Android's own command for typing does
not cover the others, and nothing is installed on the phone to get round it. A screen that never stops moving cannot be read as text; the AI
tool then uses the picture. What is inside a web page is seen as far as Android itself describes it.

It speaks the Model Context Protocol over standard input and output, revision 2026-07-28, and the earlier ones back to
2024-11-05. On Android it opens no port. For an iPhone or a simulator it uses one on this Mac's own address, which the network
cannot reach.

### Exit codes of `devices`

```text
Exit code 0 means at least one probe established the truth (zero devices is a true answer).
Exit code 1 means no probe could answer — which is not the same as "nothing is attached".
```

## Getting it

```
npx nthcase-agent@latest --version
```

That is the whole install. The package carries the binary for your machine and runs it; there is nothing to
download by hand, nothing to put on your `PATH`, and no repository to open.

**Every command on this page runs the same way**, as `npx nthcase-agent@latest <command>`. The program inside the package is
called `nth-agent`, but `npx` does not leave that name on your `PATH`, and putting `npx` in front of it asks npm for a
different package.

**Say which release runs.** With no version after the name, `npx` can run a copy that is already on the machine —
one it fetched earlier, or one installed with `npm i -g` — however old it is. With `@latest` after the name, as every
command on this page has it, `npx` asks the registry for the newest release each time. **Pin it when you care which
build runs:** `npx nthcase-agent@X.Y.Z …` runs exactly that release, every time, on every machine, until you
change the pin. **Your AI tool starts the newest release each time,** because its line has `@latest` too. To choose the release
yourself, write `nthcase-agent@X.Y.Z` in that line.

**In a project you do not trust, install the agent for good.** `npx` reads the settings and the packages of the folder it is started
in, so there it can start something else. If you open such projects with your AI tool, run `npm install -g nthcase-agent` in your home
folder, and in the line `mcp setup` prints give your AI tool the command `nth-agent mcp` in place of `npx -y nthcase-agent@latest mcp`. It
then runs the release you installed, until you install a newer one.

**`--version` prints the release you are running**, and the npm package and the binary always agree: the publish
workflow stamps the package from the release tag, runs the binary it is about to publish, and refuses to publish
if the two disagree. Its second line says where the third-party notices are (below).

**Node 18 or newer**, which is what `npx` itself needs. The agent is a Go binary — Node runs the one-file shim
that picks it, and nothing else.

**What you get if your machine is not one of the five targets** — `darwin-arm64`, `darwin-x64`, `linux-x64`,
`linux-arm64`, `win32-x64` — is a sentence saying so and naming what is built, not a broken install.

⚠️ **npm checks what it downloads.** Every package has an integrity hash in the registry, and npm compares the two before it
unpacks anything, so a damaged download fails there. The hash comes from the same registry as the package: it shows that
you got what the registry has, not who put it there.

⚠️ **There is no self-update — the agent never replaces itself — and that is still a decision.** It has no
update code path: nothing it
does on your machine changes which build runs the next time. That is not the same claim as "nothing ever
fetches a newer version" — `npx` does, when you type a command that asks for one, and that difference is the whole point:

- a **self-updating binary** rewrites itself *unasked*, on its own schedule, and has to be told where to fetch
  from — and whoever can answer that owns every device that machine drives;
- **`npx`** fetches *when you type the command*, or when your AI tool starts its line, from a registry you can inspect, list and audit, and `@X.Y.Z`
  pins it. The fleet does not move underneath somebody debugging it unless somebody ran something.

## Third-party notices

nth-agent is built with code written by others — Go's standard library and runtime, the Go modules it uses, and one
function ported from mitmproxy — and their licences ask that their notices travel with every copy of it. They are in
`THIRD_PARTY_NOTICES.txt`, which ships in this package beside this README, and `npx nthcase-agent@latest notices` prints the same text
on any machine the agent runs on. The list is made from what each published program links, not kept by hand.
nth-agent's own code is under the Apache License 2.0 (below), not under those licences.

## Licence

nth-agent is licensed under the Apache License 2.0 (see `LICENSE`, and `NOTICE` for what it includes from others). The
"NthCase" name and logo are trademarks of Unidots Software Solutions LLC and are not covered by that licence; you may not
use them for a fork or another product without our written permission. We do not accept pull requests at this time
(`CONTRIBUTING.md`); report a security problem as `SECURITY.md` says, privately, never in a public issue.

<!-- NOT-FOR-THE-REGISTRY -->

Everything above this line is the page npmjs.com renders for this package. Everything below it is ours: how this
repository is built and tested, and where its releases live. The publish workflow CUTS HERE — it does not copy
this file whole — so a section added below never reaches a customer by accident, and a file with no marker fails
the publish instead of shipping entire.

## The release page, and what it is for

`.github/workflows/release.yml` builds the three targets on a tag and publishes archives on this repository's release
page. **They are the source of the npm package, not a second way to install:** run the agent with `npx`, as everything
above this line says. The npm package above is built from exactly these bytes: the publish workflow downloads this release and
repackages it, so there is never a second build of one tag. It checks that first: every archive on the release must
be, byte for byte, the one the release workflow's run kept as an artifact for the tag's commit, or nothing is
published. Those artifacts are kept 90 days by default, so publish a release within that time, or cut a new tag.

Each archive holds the binary, this README, `THIRD_PARTY_NOTICES.txt`, and the agent's own `LICENSE` and `NOTICE`. The
notices are also attached on their own, and each build leg refuses a binary that links a module the notices do not name;
a tag whose tree has no `LICENSE` or no `NOTICE` is refused before anything is built. **The release notes are the tag's
own section of `CHANGELOG.md`**, and a tag with no section is refused before anything is published — so write the
section, commit it, and only then tag. The npm publish then refuses a release with no notices, or with notices that are
not the tag's.

If you take an archive directly anyway — to read the binary, or to check what npm shipped:

```
shasum -a 256 -c SHA256SUMS --ignore-missing
tar -xzf nth-agent_*.tar.gz
./nth-agent --version
```

⚠️ **macOS will refuse to open a hand-downloaded binary the first time, and nothing is wrong.** These binaries
are **not signed or notarized**, so Gatekeeper quarantines *anything a browser wrote* and reports *"cannot be
opened because the developer cannot be verified"*. Check the checksum above, then clear the attribute yourself:

```
xattr -d com.apple.quarantine ./nth-agent
```

**This does not apply to the npm path.** `com.apple.quarantine` is attached by the program that writes the file,
and npm does not attach it — measured, not assumed: nothing npm has installed on a development machine here
carries the attribute, while files in `~/Downloads` do. An `npx` user never sees the dialog and has no attribute
to clear. Signing and notarizing would remove the step for hand-downloads too, and need an Apple Developer ID
certificate plus a notarization submission — credentials this repository does not hold.

## The MCP Registry

`publish/mcp/server.json` is this agent's entry for the official MCP Registry, which other catalogues read. Its name is the
`mcpName` in `publish/npm/package.json`, which is how the registry knows that the npm package is ours. Both versions in it are
`0.0.0` in the tree: `.github/workflows/publish-mcp-registry.yml` puts in the tag's. A person starts that workflow, after the npm
publish of the same tag. It publishes nothing when npm does not serve that version yet, and a version the registry has cannot
be changed.

## Building

You can also build it yourself — Go is pinned by `go.mod` (one home; CI reads the same file). Its `toolchain` line names the
Go every release is built with, and the Go a `go` command fetches when yours is older (unless `GOTOOLCHAIN=local`):

```
go build ./...
go vet ./...
go test ./... -race
```
**A few seals compare this agent with the server's side of a contract** — the farm's sentences to a node, the
masking rules the server applies to a capture. They read the server's source only when a checkout has it beside this
repository, and a file there (`../nth-agent.server-sources.json`) says where each part is. Everywhere else, this
repository's CI included, they skip, and each says in its skip line that the agent was not held to that side in that
run.

**A few seals hold this tree to a list of values it must never hold** — names and ids that were in it once. The list is not
in the repository, as no value, no sum of one and no length: a seal reads it from `NTH_AGENT_FORBIDDEN_VALUES`, which CI
fills from a repository secret of that name and refuses to run without, or from a file beside the repository
(`../docs/nth-agent-private/forbidden-values.txt`). Without either they skip, and each says in its skip line that the
values were not checked in that run. CI reads every commit message a push or a pull request adds with the same rules.

CI builds and tests on Linux, runs the unit tests on Windows too, and cross-compiles **darwin/arm64, darwin/amd64,
linux/amd64, linux/arm64 and windows/amd64** — the platforms this repo claims are exactly the platforms it compiles.

**`THIRD_PARTY_NOTICES.txt` is generated, never edited by hand.** `go test ./...` fails while it is not what the
release's programs link — a module missing, a module no longer linked, a version or a licence text moved — and names
which. After a change to `go.mod`, a new import from a module, or a new Go version, rewrite it and read the diff:

```
go test . -run TestTheNoticesAreWhatTheReleaseLinks -update
```

## Tests need no phone

Every test runs without hardware, without a running adb server, and without a reachable usbmuxd: the
process seam (`android.Runner`) and the go-ios seam (`ios.Lister`) are injectable. Parser fixtures are
verbatim captures from a real machine wherever one could be taken — with the machine's and its phones' names, serials
and ids replaced by invented ones of the same shape — and every invented fixture is labelled as invented, with the case
it stands for, in the fixture directory's README.
