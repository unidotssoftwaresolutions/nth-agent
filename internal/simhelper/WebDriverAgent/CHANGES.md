# What this is, and what nth-agent changed

This is the source of WebDriverAgent 13.2.0, from https://github.com/appium/WebDriverAgent at the tag `v13.2.0`
(commit `db1ef4a05cdd984ca39e4d0d7484f08e83a32d42`). Its licence is `LICENSE`. It carries three libraries of others:

- CocoaHTTPServer, BSD: `WebDriverAgentLib/Vendor/CocoaHTTPServer/LICENSE`
- RoutingHTTPServer, MIT: `WebDriverAgentLib/Vendor/RoutingHTTPServer/LICENSE`
- CocoaAsyncSocket, public domain: said at the top of each of its files

nth-agent builds it on your Mac, with your Xcode, for an iOS simulator. Nothing built is shipped.

## Changed in `WebDriverAgentLib/Routing/FBWebServer.m`

1. The picture stream is never started. It listens on every network interface.
2. The server listens on 127.0.0.1 alone, whatever `USE_IP` says.
3. A request is answered only when the SHA-256 of its `X-Nth-Agent-Key` header is the one in `NTH_AGENT_KEY_SHA256`. With
   none set, no request is. iOS writes an app's environment to its log, so the key itself is not in it.
4. No `Access-Control` header is sent, so a browser lets no web page read an answer.
5. The stop address waits 0.3 seconds before it stops. Stopping at once crashed, because the answer was still being written.

## Changed in `WebDriverAgentLib/Utilities/FBXPath.m`

- On iOS, the element the keyboard types into is written with `focused="true"` in the page source; no other element is
  given the attribute. Upstream writes `focused` only on tvOS, where it means something else.

## Changed in the project

- Only the two targets a simulator needs are left, `WebDriverAgentRunner` and `WebDriverAgentLib`, and one scheme. Left
  out: tvOS, the tests, the app icon with its script, and the headers no source file includes.
- The bundle ids are `com.nthcase.agent.helper` and `com.nthcase.agent.helper.lib`.
- No signing team, identity or profile setting is left.

Every other file is upstream's, byte for byte.
