# Changelog

What changed for people in each release of Pinky, newest first. A version is the release's date in Asia/Shanghai and that day's count: 2026.1107.2 is the second release of 7 November 2026. Notes wait under "Unreleased" until the next release takes them; see [docs/RELEASING.md](docs/RELEASING.md).

## Unreleased

- The mirror of a remote Windows PC now lags less behind the PC: it starts at 1280x720 for new PCs, skips pictures that waited too long in a queue instead of showing them late, and the updated screen agent on the PC captures and encodes faster (update `screen_agent.py` on that PC and restart it).
- Agents can now run `winapp ui` commands on a remote Windows PC through a new `phone_winapp` tool, such as listing windows, inspecting controls, clicking and typing, with read-only mode, rules and approvals applying as for other actions. `phone_launch` opens an app on a Windows PC from its full `.exe` path.
## 2026.1230.2 (2026-12-30)

- When an iPhone or iPad answers neither of the two ways Pinky reads its screen, Pinky now tries to connect again after about 15 seconds instead of 30. Thanks to @codychen123.
- A task's recording no longer reads the screen while Pinky waits to try again. If the task ends during that wait, the recording leaves out its last pictures that no screen read has checked. Thanks to @codychen123.

## 2026.1230.1 (2026-12-30)

- In Pinky on Android, the box for a scheduled task's text now shows several lines, takes line breaks and scrolls when the text is long. Thanks to @davuses.
- On an iPhone or iPad, when Pinky's connection for reading the screen times out after a web page and it can't tell which app is in front, it now tries again after 10 seconds instead of 30. Thanks to @codychen123.

## 2026.1229.7 (2026-12-29)

- In Ask Pinky's usage, on the computer and in the phone apps, a cost just under a dollar now shows as US$1.00 instead of US$1.000. Thanks to @6moran.

## 2026.1229.6 (2026-12-29)

- Scheduled tasks that tell you at most once a day no longer do so too early on the day the clocks go forward, when the wait ends in the hour they skip. Thanks to @HanjingLaura.

## 2026.1229.5 (2026-12-29)

- When an agent waits for the screen to change, Pinky no longer returns at once because the screen has text it read from the picture, as on iPhones.
- On an iPhone, an agent's swipe back from the left now also works when it starts a little way in from the edge.

## 2026.1229.4 (2026-12-29)

- When Pinky starts in the background, as after an automatic update, it no longer keeps showing a phone's screen in a window you can't see. On an iPhone that kept the camera black and the microphone from working in every app.

## 2026.1229.3 (2026-12-29)

- When Pinky can't save that it skipped a scheduled task because the phone was busy or offline, it no longer waits all over again before telling you. Thanks to @HanjingLaura.

## 2026.1229.2 (2026-12-29)

- On an iPhone, Pinky can now also type into a chat's input bar that changes its width as it moves down when the on-screen keyboard hides, and it waits for the bar to stop moving first.

## 2026.1229.1 (2026-12-29)

- Long Ask Pinky tasks no longer stop with a 403 or 413 error on model services that limit the size of a request: Pinky now clears old screenshots before a request grows too large. Thanks to @surqing.
- When Pinky clears old screens during a long task, the pictures you shared with the task now go last.

## 2026.1228.5 (2026-12-28)

- On a Youdao YDD011, the live picture in Pinky on the computer is now the right way up, and clicks land where you see them. Thanks to @libukai.

## 2026.1228.4 (2026-12-28)

- On an iPhone, Pinky can now type into a chat's input bar that moves down and loses its focus when the on-screen keyboard hides.

## 2026.1228.3 (2026-12-28)

- When Pinky can't save that you deleted, paused or resumed a scheduled task, as with a full disk, the task now stays as it was, so you can try again.

## 2026.1228.2 (2026-12-28)

- When Pinky can't save a scheduled task, as with a full disk, the task keeps its previous settings, and saving again no longer creates a duplicate. Thanks to @HanjingLaura.

## 2026.1228.1 (2026-12-28)

- On an iPhone, the diagnostic log now marks status bar details that come from an earlier read, so a report about a tap near the top of the screen is not misread. Thanks to @HanjingLaura.

## 2026.1227.5 (2026-12-27)

- On an iPhone, when another app is in front after Pinky typed text by keys, Pinky now only tells the agent to check the field first, and no longer also to type the text again. Thanks to @HanjingLaura.

## 2026.1227.4 (2026-12-27)

- A phone that is unlocked while Pinky reads its screen no longer goes back to showing as locked for a moment.
- If you turn on screen recording just as Pinky reads a locked phone, the lock screen no longer risks ending up in the recording.

## 2026.1227.3 (2026-12-27)

- A phone that was just unlocked no longer shows as locked for a moment when an older answer about its lock arrives late.

## 2026.1227.2 (2026-12-27)

- On an iPhone, when another app comes to the front while Pinky checks whether pasted text went in, and stays there, Pinky now stops instead of typing the text again or pressing Return in that app. Thanks to @HanjingLaura.

## 2026.1227.1 (2026-12-27)

- A scheduled task that you pause, edit or delete while Pinky checks the phone for it no longer runs, and the same time never runs twice. Thanks to @HanjingLaura.
- If you change a scheduled task's condition while it runs, the result for the old condition no longer keeps you from hearing of the first match for the new one. Thanks to @HanjingLaura.
- When Pinky can't save that a scheduled task starts, as with a full disk, it now waits and tries again instead of running a task it has no record of.

## 2026.1226.6 (2026-12-26)

- `pinkyctl version` and `pinkyctl needs` now refuse a word or a flag they don't take and exit with status 2, as Pinky's other commands do, and `-h` says what they do. Thanks to @6moran.

## 2026.1226.5 (2026-12-26)

- A chat's button that says "Send message" is no longer taken for a payment because a price stands somewhere in the chat, as was already so for "Send". It stays a payment when an amount is in the message box, on the button or right beside it.

## 2026.1226.4 (2026-12-26)

- On an iPhone, when an app doesn't report which text box is active, as Xianyu's don't, agents that type now read what Pinky saw: whether the text shows on the screen now, or that the on-screen keyboard was showing and typing again may fail the same way. They are told to look first, and to tap the on-screen keys where that helps, instead of typing again and again. Typing into such boxes may still not work.

## 2026.1226.3 (2026-12-26)

- On iPads connected through Pinky on the iPhone (WebDriverAgent), and on iPad Simulators, Pinky now also names and reads the app on top when its window lies over an app that fills the screen. Reading the screen of such an iPad takes 0.1 to 0.2 seconds longer.
- On such an iPad before iPadOS 26, Pinky names no app while Slide Over is open, and agents can't read the screen. Close Slide Over to go on.
- On such an iPad, Back does nothing while Pinky can't tell which app is on top, and agents read why and what to do.
- On such an iPad, agents that read the screen right after opening an app now see the app more often at the first try.

## 2026.1226.2 (2026-12-26)

- On iPads connected through Pinky on the iPhone (WebDriverAgent), and on iPad Simulators, Pinky now names and reads the app on top when apps are in windows. Before, it could take such a screen for the home screen, so agents saw only the Dock.
- On such an iPad, when Pinky can't tell which app is on top, as in the app switcher, it says so instead of guessing, and doesn't empty a text field before typing. Agents can open the app to go on.
- On such an iPad, a tap no longer lands on a notification's banner that lies over an app's window.

## 2026.1226.1 (2026-12-26)

- On iPads connected through Pinky on the iPhone (WebDriverAgent), and on iPad Simulators, agents now tap the right place too when an app is in a window that doesn't fill the screen, whichever way the iPad is turned. When Pinky can't tell where the window is, it gives a place only to items whose text it finds on the screen. Reading an app in a window takes about half a second longer.
- iPhone apps on such an iPad, which show in the middle of the screen or enlarged, are now tapped in the right place as well.

## 2026.1225.5 (2026-12-25)

- On an iPad, agents now tap the right place when an app is in a window that doesn't fill the screen, and see the items in the window's lower part. Taps could land on another item than the one the agent chose, and than the one Pinky checked against your rules. When Pinky can't tell where the window is, it gives a place only to items whose text it finds on the screen. This doesn't cover iPads connected through Pinky on the iPhone (WebDriverAgent) or iPad Simulators yet: keep the app full screen there.

## 2026.1225.4 (2026-12-25)

- Ask Pinky now knows the prices of GPT-6.3 Astra, GPT-6.2 Sol, Gemini Neon, Gemini Helium, Qwen4 Max and GLM-5.4 (on Z.ai): you see what they cost, and a long task with them is no longer stopped well before it reaches your cost limit. Thanks to @pseudoyu.
- These models are now among the suggested ones in Ask Pinky's settings. The defaults stay the same. Thanks to @pseudoyu.

## 2026.1225.3 (2026-12-25)

- A scheduled task whose time comes up while Pinky is still connecting to the phone, as right after Pinky starts or the computer wakes, now waits up to 3 minutes for the phone instead of being skipped as not connected. Thanks to @pseudoyu.
- A scheduled task skipped because an iPhone was locked on Wi-Fi now says the phone was locked, not that it wasn't connected. Thanks to @pseudoyu.

## 2026.1225.2 (2026-12-25)

- Ask Pinky now offers Claude Opus 5.6 and Sonnet 5.6, counts their cost correctly, and lets another model take over when they decline a request. Thanks to @pseudoyu.
- Ask Pinky no longer acts on half of an answer that was cut off, and Continue works after the model declined in the middle of one. Thanks to @pseudoyu.
- When a phone drops off for a moment, Ask Pinky now waits for it, looks at the screen again and goes on with the task. If the phone comes back but needs you to do something first, Pinky asks you. Thanks to @pseudoyu.
- With OpenAI's models, the cost Ask Pinky shows and its cost limit now include what OpenAI charges for writing its prompt cache. Tasks used to look 5 to 14% cheaper than they were. Thanks to @pseudoyu.
- Memory now keeps everyday notes with numbers, such as the day of the month you are paid, your metro line, "within a 10 minute drive" or a budget. It used to refuse them as addresses or long numbers. Thanks to @pseudoyu.
- On GNOME, an approval now also sends a notification, so you don't miss it when another window covers it; clicking it brings the approval back. Thanks to @pseudoyu.
- Pinky now notifies you every time an agent waits for you to unlock a phone, not only the first time, and the notification goes away once the phone is unlocked. Thanks to @pseudoyu.
- Agents that connect while Pinky is still opening a phone or an iOS Simulator now wait for it, instead of asking you to connect one. Thanks to @pseudoyu.
- While one phone is connecting, Pinky now notices right away when you plug in, unplug or lock another. Thanks to @pseudoyu.
- An agent's task no longer ends when the phone fails to connect at the first try after you allowed USB debugging or unlocked it. Thanks to @pseudoyu.
- An Android phone that leaves its Wi-Fi keeps its name in Pinky, and no longer shows up a second time under its network address. Thanks to @pseudoyu.
- An iOS Simulator that takes more than 30 seconds to connect is no longer started over halfway, which could go on for minutes on a busy Mac. Thanks to @pseudoyu.
- An iOS Simulator no longer stays online with every action failing after its helper stopped: Pinky starts the helper again within seconds. One you shut down no longer starts again by itself. Thanks to @pseudoyu.
- Pinky and Appium can now use the same iOS Simulator at the same time. For this, Pinky builds its Simulator helper again once after this update, which takes about a minute, and the old helper's icon stays on your Simulators; you can delete it unless Appium uses it. Thanks to @pseudoyu.
- After an update of Pinky, Claude Code and other agents on the newest MCP protocol learn again that its tools changed, without a new session. Tools they had already used may stay as they were until a new one. Thanks to @pseudoyu.
- Agents built with the Python MCP SDK now read "Pinky is not running" when Pinky is closed, instead of failing with an error. Thanks to @pseudoyu.

## 2026.1225.1 (2026-12-25)

- Sharing a very long text to Pinky on your phone now says that only its first 20,000 characters go with the task, and the answer says so too. On the iPhone, long texts in languages such as Hindi and Thai are no longer refused. Thanks to @pseudoyu.
- Dragging the timeline of a paused recording always stops on the picture at that time, also on a busy computer, and shows it sooner. Thanks to @pseudoyu.

## 2026.1224.21 (2026-12-24)

- On an Android phone, an approval that has just come up over another app no longer takes a touch meant for that app: it waits half a second first, as on the computer.

## 2026.1224.20 (2026-12-24)

- An approval that just came up or moved no longer takes a click meant for something else: it waits half a second first, so a double-click on Allow answers only one. Thanks to @pseudoyu.

## 2026.1224.19 (2026-12-24)

- When one approval takes the place of another in the floating approval window, a click or a More options menu begun on the first no longer answers the new one, also when a new agent asks to connect. Thanks to @pseudoyu.

## 2026.1224.18 (2026-12-24)

- In Activity, Tab now goes past the list of tasks in one step, and the arrow keys, Home and End move inside it. The list of apps for a new agent works the same way. Thanks to @pseudoyu.

## 2026.1224.17 (2026-12-24)

- On Linux with GNOME, an approval that appears while you type in another app is no longer answered by the Return, Space or Esc you press: click it first, or use Tab. Thanks to @pseudoyu.
- When one approval takes the place of another in the floating approval window, Return, Space and Esc wait until you click the new one, so you can't answer it before you have read it.

## 2026.1224.16 (2026-12-24)

- On Linux, you can now quit Pinky from its window with Ctrl+Q or File › Quit, also on desktops that show no tray icon. Thanks to @pseudoyu.

## 2026.1224.15 (2026-12-24)

- On Linux, agents now find a Pinky that runs as a service, also when it started before you logged in or you have logged out since. Thanks to @pseudoyu.

## 2026.1224.14 (2026-12-24)

- Activity now shows all the tasks Pinky keeps as you scroll down, not only the newest 200, and so does a search there. Thanks to @pseudoyu.

## 2026.1224.13 (2026-12-24)

- With a long history, Pinky no longer keeps agents waiting for minutes after it starts while it deletes old activity. Thanks to @pseudoyu.

## 2026.1224.12 (2026-12-24)

- Exporting a long history from Activity no longer leaves out screenshots when it takes more than two minutes, and needs far less memory. Thanks to @pseudoyu.

## 2026.1224.11 (2026-12-24)

- If Pinky cannot read its settings file, it no longer deletes activity older than 30 days: everything is kept, and no usage statistics or crash reports are shared. Thanks to @pseudoyu.
- If your computer's video decoder fails while Pinky makes a recording smaller, the original recording is now kept instead of being replaced by one that freezes partway. Thanks to @pseudoyu.

## 2026.1224.10 (2026-12-24)

- Drags and pinches by agents no longer risk being slow on Android phones that report a screen size of another shape than their picture. Thanks to @pseudoyu.

## 2026.1224.9 (2026-12-24)

- Virtual iPhones that vphone 3 runs on your Mac now show up in Pinky, beside your real iPhones. Thanks to @ljh740.
- Agents tap in the right place after you fold or unfold an Android phone while it is connected. Thanks to @pseudoyu.

## 2026.1224.8 (2026-12-24)

- When you watch a task's recording, the outline is around what the agent acted on again; at the default recording size it was too far down and to the right. Smaller recordings made before this update show no outline. Thanks to @pseudoyu.

## 2026.1224.7 (2026-12-24)

- Clicks on the mirror now land where you make them on Android phones that send a smaller picture than their screen without saying so, such as the OPPO R15. Thanks to @pseudoyu, and to @rebornto for the measurements.

## 2026.1224.6 (2026-12-24)

- An Android phone whose screen lock is Swipe no longer needs a PIN in Pinky: tasks you or an agent start open its lock screen by themselves, and you can unlock it from the computer with one click. Scheduled tasks still leave a locked phone alone. Thanks to @pseudoyu.

## 2026.1224.5 (2026-12-24)

- Agents can now save the report of a task they handed to Pinky, with its steps and screenshots, for up to a day after it ended. Reports saved by agents leave out what you quoted from Pinky's replies. Thanks to @pseudoyu, and to @yingfei-m for the idea.

## 2026.1224.4 (2026-12-24)

- On Android phones without Pinky on the phone, a rotation set or put back while Pinky reads the screen now stays, and a screen that turns a little late is no longer reported as failed. Thanks to @pseudoyu.

## 2026.1224.3 (2026-12-24)

- Tapping "Sign out" or "Log out" on a page that shows a price no longer asks you to approve a payment. Thanks to @SamuelZ12.

## 2026.1224.2 (2026-12-24)

- When you stop a task while an agent is changing one of the phone's settings, such as rotation, dark mode or an app's language, Pinky now puts that setting back too, also when the connection dropped for a moment during the change. Thanks to @pseudoyu.

## 2026.1224.1 (2026-12-24)

- When an agent reads a phone's network traffic, login codes and tokens inside redirects, links and nested JSON are now hidden too. Thanks to @pseudoyu.

## 2026.1223.9 (2026-12-23)

- When an iPhone sends no picture and taps do nothing, Pinky now says that a VPN or proxy app on the iPhone may be the cause and to turn it off there. Thanks to @guoronz for finding it.

## 2026.1223.8 (2026-12-23)

- When an iPhone's or iPad's accessibility service stops answering for about two minutes, Pinky now restarts that service once by itself, and asks you to restart the phone only if that doesn't help. We haven't been able to try this on a phone in that state yet. Thanks to @rayyyyw for the detailed logs.

## 2026.1223.7 (2026-12-23)

- On Android, text typed into a field that does not take the focus when tapped, such as a disabled one or a date field that opens a picker, can no longer press a pay button without asking. Thanks to @pseudoyu.

## 2026.1223.6 (2026-12-23)

- On Android, Pinky now asks before typed text can press a pay button while nothing on the screen has the focus, such as in a payment dialog that just opened. Thanks to @pseudoyu.
- When one step could press several buttons, choosing **Allow for this task** for one kind of step no longer lets another kind through, and the approval names the payment first.

## 2026.1223.5 (2026-12-23)

- On Android screens that mix a web page with the app's own buttons, Pinky now asks before an agent presses the app's pay button with Enter, also when something on the page was focused before. Thanks to @pseudoyu.

## 2026.1223.4 (2026-12-23)

- On Android, Pinky now also asks when an agent presses a focused pay button with Enter or by typing a space, instead of tapping it; before, that went through without asking. Thanks to @pseudoyu.

## 2026.1223.3 (2026-12-23)

- Pinky now also asks when an agent swipes or drags on a pay button without really leaving it, since the phone may take that for a tap; before, only taps asked. Swipes and drags on an app's passcode keypad that you can't see in Pinky are refused, as taps are. Thanks to @pseudoyu.
- With **Ask before payments, messages and deletions**, Pinky now also asks before buttons such as 继续安装, 仍要安装, 立即拨打 and "Agree and install". Selling or redeeming everything (全部卖出, 全部赎回) now always counts as a payment. Thanks to @pseudoyu.
- Checking for updates no longer fails when GitHub's download link hangs: after 20 seconds, Pinky gets the release through GitHub's API instead. Thanks to @pseudoyu.

## 2026.1223.2 (2026-12-23)

- Pinky now also asks before pay buttons such as "Agree and pay", "Proceed to checkout", 极速支付, 免密支付 and 今すぐ購入, which agents could tap without asking. Thanks to @pseudoyu.

## 2026.1223.1 (2026-12-23)

- Stopping a task while its agent on this computer is reconnecting now holds: the agent needs your Allow before it can use the phone again. Thanks to @pseudoyu.
- **Hide codes from agents** now also hides codes written in parentheses, and codes that a message calls 动态密码, 短信码, ワンタイムパスワード or 보안코드. Thanks to @pseudoyu.
- Pinky no longer starts a scheduled task while it is quitting, and running a task now while another one starts at the same moment says that one is already running. Thanks to @lvhaojie456.

## 2026.1222.9 (2026-12-22)

- Stop now also covers tasks an agent hands to Pinky. After you stop an agent on a phone, it can't get back there by handing Pinky a new task or carrying on an old one without asking you, and stopping such a task holds the agent itself back too. One card asks you for all of them. You can still continue a stopped task yourself, without a card.

## 2026.1222.8 (2026-12-22)

- Stopping a task no longer locks that agent out of the phone for as long as its session lasts. When it wants to use the phone again, however long after the Stop, Pinky asks you first and says which task you stopped and when. If you deny or don't answer, it can't ask again for at least 10 minutes. Thanks to @tangh.
- Jumping to a later step of a screen recording now shows the right picture when the phone was turned earlier in the task. Thanks to @pseudoyu.

## 2026.1222.7 (2026-12-22)

- **Use away from home** now also offers **Enter address…** when Tailscale runs on the computer but Pinky can't see it on the phone. This is for Android phones that keep a proxy app on and run Tailscale in an app that doesn't need Android's VPN. We haven't tried such an app on a phone yet. Thanks to @rr5201314 for the request.
- An Android phone set up at a tailnet address you entered can be turned on again after it restarts, even if you had clicked **Connect** for it in **Add phone**.

## 2026.1222.6 (2026-12-22)

- A daily scheduled task set to tell you "At most once a day" now also tells you on the day the clocks go forward. Thanks to @pseudoyu.

## 2026.1222.5 (2026-12-22)

- When Pinky restarts for an update while an agent is using a phone, the agent is now told to check the phone first instead of repeating its last action. Thanks to @pseudoyu.

## 2026.1222.4 (2026-12-22)

- When you quit Pinky and open it again, an agent that calls a tool at that very moment is no longer told that Pinky quit during the call. Thanks to @pseudoyu.

## 2026.1222.3 (2026-12-22)

- Pinky no longer quits or stops reading the screen when an iPhone's accessibility service sends data it cannot make sense of. Thanks to @pseudoyu.

## 2026.1222.2 (2026-12-22)

- On Android, tapping a button that opens the passkey sign-in sheet, or closing that sheet, no longer comes back as uncertain or stops a batch. Thanks to @pseudoyu.

## 2026.1222.1 (2026-12-22)

- When several phones are connected, the list agents get now says which are iOS Simulators or Android emulators, so they can tell them from your real phones. Thanks to @tangh.

## 2026.1221.3 (2026-12-21)

- In an exported history report, a task, step or mark that took just under a minute now reads "1 min 0 s" instead of "60.0 s". Thanks to @6moran.

## 2026.1221.2 (2026-12-21)

- Apple has removed LocalDevVPN from the App Store, so Pinky no longer sends you there for it. Installing the lite Pinky on an iPhone now explains how to download LocalDevVPN again from your App Store purchases if you had it before, that Pinky on the computer works without it, and that a paid Apple Developer account gets the full Pinky, which doesn't need it.

## 2026.1221.1 (2026-12-21)

- While an iPhone's or iPad's accessibility service isn't answering, a task's screen recording no longer re-reads the screen many times a second, and Pinky's log no longer fills with thousands of repeated lines that push out the earlier ones. Thanks @rayyyyw for the report.

## 2026.1220.6 (2026-12-20)

- Unlocking an iPhone from the computer now presses Home to wake a dark screen that Pinky took for lit, instead of swiping on a black screen, and says when the screen may not have woken up. Thanks @noahark for the report.
- Pressing Home under the phone's picture to wake a locked phone no longer pauses the agent working on it: it carries on as soon as the phone is unlocked. Thanks @noahark for the report.

## 2026.1220.5 (2026-12-20)

- On an iPhone, a swipe that starts a few pixels inside the bottom or left edge now starts on the edge itself, so it can go home or back instead of scrolling the app. Agents are also told to use phone_key home or back for that. Thanks @noahark for the report.

## 2026.1220.4 (2026-12-20)

- When your Mac is on your iPhone's Personal Hotspot and the iPhone doesn't announce itself on the network, Pinky now finds it there also when the iPhone won't say who it is until Pinky opens a session with it, instead of leaving it offline. Thanks @SamuelZ12 for the report and the log.

## 2026.1220.3 (2026-12-20)

- When an agent's settings file isn't valid JSON, Settings › Agents now says on which line and column also for a mistake inside a value, such as `tru` for `true` or a number with a leading zero, where it used to give no place. Thanks @6moran.

## 2026.1220.2 (2026-12-20)

- Typing on an iPhone now works in apps whose text fields let go of the cursor when the on-screen keyboard hides: Pinky gives the field its focus back before it types. Based on work by @wizd.
- Typing on an iPhone now works in apps that ignore pasted text but take keys, such as some search fields: Pinky types the text as keys instead and says so. Thanks @SamuelZ12 for testing both in SkinX.

## 2026.1220.1 (2026-12-20)

- Ask Pinky has a ready-made setting for Rapid-MLX, a model server that runs on Macs with Apple silicon, next to Ollama and LM Studio. Thanks @raullenchai.

## 2026.1219.2 (2026-12-19)

- Agents can now double- or triple-tap: `phone_tap` takes a `count`, and the taps reach the phone as one quick gesture, so what a double tap opens works too, such as Type to Siri at the bottom of an iPhone's screen. Pinky asks about a double tap as it would about a single tap at the same place. Thanks @feichangyl.

## 2026.1219.1 (2026-12-19)

- On Android, agents now read a slider's value along with its name, such as "Media volume, 33%", as they already did on iPhone, so after dragging a slider they see where it ended. Thanks @pseudoyu.
- When an agent's settings file isn't valid JSON, Settings › Agents now gives the right column for the mistake also when the line has Chinese or other non-English text, or the file starts with a byte order mark. Thanks @6moran.

## 2026.1218.4 (2026-12-18)

- `pinky decide -h`, `--help` and `help` now print the command's usage and exit with status 0, instead of failing with status 2 as a missing request and decision. Thanks @6moran.

## 2026.1218.3 (2026-12-18)

- When you hand a phone back and Pinky then cannot read its screen, the agent still learns that you handed it back and gets your note. Thanks to @pseudoyu.

## 2026.1218.2 (2026-12-18)

- With several Node prereleases installed through nvm or fnm, Pinky now uses the newest one, so rc.10 comes before rc.9. Thanks to @dhyabi2.

## 2026.1218.1 (2026-12-18)

- Web mirror (Settings › Phones › Web mirror) now shows the screen of a phone that sends its HEVC video settings in separate pieces, instead of staying blank.
- Opening an app by a word from its app ID now picks the app whose ID has that exact word as one of its parts, also when an earlier part only contains the word.

## 2026.1217.10 (2026-12-17)

- Installing an Android app you built now shows its own name and version, also when its manifest has a label or version under another prefix, such as tools:.

## 2026.1217.9 (2026-12-17)

- An error from Pinky on an iPhone while it pairs no longer shows a garbled character where a long message in Chinese or with emoji was cut short.
- Installing an app on an Android phone no longer leaves a copy of it on the phone when the connection drops during the install, and copies left by earlier installs are removed.

## 2026.1217.8 (2026-12-17)

- With Route over the cable during tasks on, an Android phone that stops answering while Pinky sets up its route no longer stalls Read network traffic until Pinky restarts.

## 2026.1217.7 (2026-12-17)

- An Android phone on Wi-Fi with both IPv4 and IPv6 is now reached at its new address as soon as it announces one, instead of at its old IPv4 address until that runs out.

## 2026.1217.6 (2026-12-17)

- Pinky on an Android phone no longer gets stuck on the background screen when its Wireless debugging connection closes while it is sending.

## 2026.1217.5 (2026-12-17)

- Listing the files in an Android phone's Pinky folder no longer hangs, or breaks the next file step, when the phone refuses to read a folder in it.

## 2026.1217.4 (2026-12-17)

- With Route over the cable during tasks on, an Android phone no longer loses its web for the rest of a task when its connection drops for a moment or it moves from the cable to Wi-Fi.

## 2026.1217.3 (2026-12-17)

- Installing an iPhone app from a .app folder now works when its path ends in a slash, as tab completion writes it, instead of being refused as not an app.

## 2026.1217.2 (2026-12-17)

- An approval withdrawn before you answered it (the agent stopped, or the task ended) is now kept with no waiting time, instead of a huge negative one in exported tasks.

## 2026.1217.1 (2026-12-17)

- New switch in Settings › Phones: Add new Android phones automatically. Turn it off and an Android phone or emulator Pinky hasn't used waits in the list as a new phone until you choose Use; until then Pinky installs nothing on it, changes nothing on it and lets no agent use it. Phones you've used before, and emulators you start from Add phone, connect as before.
- A scheduled task set to run once, on a day when the clocks go forward at midnight (as in Chile), now runs on that day instead of a day early.

## 2026.1216.10 (2026-12-16)

- On Android, a tap that opens the share sheet or the photo picker, or that shares or picks a photo there, no longer comes back as uncertain or stops a batch. Thanks @pseudoyu.

## 2026.1216.9 (2026-12-16)

- `pinky app` with a word it does not take, such as `pinky app now --verbose`, now stops with its usage instead of starting without the flags after the word, as `pinky daemon`, `pinky mcp` and `pinky update` already do. Thanks @6moran.

## 2026.1216.8 (2026-12-16)

- On the iPhone, swipe a task in Activity to delete it with its steps, screenshots and recordings, and touch and hold a task's words to select and copy them. Thanks @ljh740.

## 2026.1216.7 (2026-12-16)

- The mirror of an iPhone or iPad no longer shows a black strip at the right and bottom, so the frame around it is even whichever way the phone is turned, and an iPad's rounded corners no longer cut into its status bar. Thanks @liuzhiquann.

## 2026.1216.6 (2026-12-16)

- On Android, a tap that opens or answers a permission dialog, or a button that closes its app and shows the home screen, no longer comes back as uncertain or stops a batch. Thanks @pseudoyu.

## 2026.1216.5 (2026-12-16)

- While an iPhone's or iPad's accessibility service does not answer, Pinky asks it at most every 15 seconds and answers the screen reads in between at once, so an agent no longer waits seconds for each read that cannot succeed. The words about restarting, for agents and in the checkup, now name the iPad on an iPad.

## 2026.1216.4 (2026-12-16)

- On an iPhone, when a tap at the top left opens another app, the result now says the status bar's ◀ link back to another app may have taken it, and the log lists the status bar's items before every tap so the cause can be found.

## 2026.1216.3 (2026-12-16)

- iPhones and iPads on iOS 27 now turn the screen without Pinky on the iPhone when the phone supports it (tried on iOS 27.2), for agents and for Rotate in the ⋯ menu under the phone. Thanks @ljh740.

## 2026.1216.2 (2026-12-16)

- Nano payment links (`nano:` and the older `xrb:`) now ask under Payments, like Bitcoin and the other wallet links. Thanks @dhyabi2.

## 2026.1216.1 (2026-12-16)

- On an iPhone, a tap is no longer sent when a notification banner that is still sliding in covers its target. On any phone, a tap that brings another app to the front now says which app came up and returns uncertain instead of settled, so an agent that did not mean to open it goes back instead of carrying on there. Thanks @bbnotcode for the logs.

## 2026.1215.7 (2026-12-15)

- Unlock without asking now works on phones such as the Galaxy Z Flip4, whose touchscreen sends a key of its own when the phone wakes: Pinky no longer takes that for the person touching the phone and pausing the task. Thanks @JTBCPD for tracking it down.

## 2026.1215.6 (2026-12-15)

- On an iPad in landscape, elements on the Home Screen, Dock, App Library and in system alerts now show where they really are, so tapping them by ref, reading their lists and telling whether the screenshot shows them work there too. Thanks @ArietidsZ for the detailed report.

## 2026.1215.5 (2026-12-15)

- Network traffic an agent reads no longer shows a token in the part of a link after #, where some sign-ins put it, nor a credential written after "Bearer" on the next line or after a tab. Thanks @751836594.

## 2026.1215.4 (2026-12-15)

- An agent can now fold a foldable iPhone (the iPhone Duo, on iOS 27) with phone_device: closed, half open or open. As the phone folds, whether the agent or the person folds it, Pinky follows it to the screen in use. Thanks @ljh740.

## 2026.1215.3 (2026-12-15)

- A size just under the next unit now shows in that unit: the update card says 1.0 MB instead of 1024 KB, and an agent reading network traffic sees 1.0 MB or GB instead of 1024.0 KB or MB. Thanks @6moran.

## 2026.1215.2 (2026-12-15)

- When Pinky cannot check in time whether a notification banner has come over a spot near the top of an iPhone's screen, it no longer taps there blindly: the agent is told once and taps again if nothing covers it. Each tap's check is now in the log too. Thanks @bbnotcode for reporting it again.

## 2026.1215.1 (2026-12-15)

- When an iPhone's screen reading stops answering, Pinky now keeps counting across reconnections of the phone, so the advice to restart the iPhone shows up even if the phone was connected again meanwhile. Thanks @pseudoyu, and @hpizaia for reporting it.
- When an agent connects to a phone and its first look at the screen fails, Pinky now tells it that the phone stays with its task, so it can ask you for help or let the phone go instead of leaving it taken.

## 2026.1214.5 (2026-12-14)

- When an agent copies files from the computer to the phone's Pinky folder, a file that is swapped for a link while it is being copied is now refused, so the file the link points to no longer reaches the phone in its place. Thanks @RubberDuck-OpenSourceTeam.

## 2026.1214.4 (2026-12-14)

- **What's new** on the update card now shows the changes of every release since the version you run, not only the newest one, so you can see everything an update brings before you install it. Thanks @KorenKrita.

## 2026.1214.3 (2026-12-14)

- An approval no longer comes twice on the computer, as the floating approval card and a notification that covered it: the card alone shows it. Unlocking a phone and steps on the phone still come as notifications.

## 2026.1214.2 (2026-12-14)

- On Android phones, opening an app by name and showing app names no longer wait while Pinky reads the phone's app list again: it uses the list it has and refreshes it in the background. Thanks @KorenKrita.

## 2026.1214.1 (2026-12-14)

- Installing Pinky on an iPhone with a paid Apple developer team now gets the full Pinky with its own VPN instead of the lite version that needs LocalDevVPN. Thanks @pseudoyu, and @bkonia for the report.

## 2026.1213.9 (2026-12-13)

- Setting a phone's simulated location to a latitude or longitude of NaN is now refused instead of passed on to the phone. Thanks @sarankumar1325.

## 2026.1213.8 (2026-12-13)

- Sizes just under the next unit now read in that unit: 1 MB instead of 1000 KB, 1 TB instead of 1000 GB. Thanks @sarankumar1325.

## 2026.1213.7 (2026-12-13)

- When Pinky starts while your Mac is already on your iPhone's Personal Hotspot, it now finds the iPhone there instead of leaving it offline. Thanks @SamuelZ12.
- If macOS doesn't let Pinky look for iPhones on your network, the iPhone's checkup now says so and opens the Local Network setting.

## 2026.1213.6 (2026-12-13)

- On an iPhone whose connection is slow, screen reads no longer take ten seconds or more each when the phone is slow to list its running apps. Thanks @bbnotcode.

## 2026.1213.5 (2026-12-13)

- On an iPhone, a tap no longer lands on a notification banner that came after the agent read the screen: Pinky looks again just before it taps, and when a banner now covers the spot, it taps nothing and tells the agent. Thanks @bbnotcode.

## 2026.1213.4 (2026-12-13)

- Pinky on an Android phone now counts a screen that is off, or shows only the always-on clock, as locked: the agent asks you to turn the phone on instead of reading an empty screen again and again. Thanks @pseudoyu.

## 2026.1213.3 (2026-12-13)

- While another agent on an Android phone (such as Claude Code in Termux) is using it, Pinky's own screens there now say so, with a **Stop** button. **Start** waits until it's done, and the floating button hides meanwhile, so it no longer gets in the agent's way. Thanks @pseudoyu.

## 2026.1213.2 (2026-12-13)

- A scheduled task in Pinky on an Android phone now waits, up to 15 minutes, while another agent on that phone (such as Claude Code in Termux) is using it, instead of failing and losing that run. Thanks @pseudoyu.
- Connecting an Android phone by IP address or Tailscale address that has not allowed this computer yet now waits for you to tap Allow on the phone, instead of failing at once. Thanks @pseudoyu.
- While an iPhone's accessibility service is not answering, a batch step that swipes until some text shows no longer stops at a row that is still scrolled out of view. Thanks @pseudoyu.
- The diagnostics in **Help › Send Feedback…** no longer include task titles or Tailscale login names. Thanks @pseudoyu.

## 2026.1213.1 (2026-12-13)

- An Android phone you add with **Add phone › Android › Connect by IP address** now connects again by itself after Pinky, adb or the computer restarts, and says why while it is offline. Removing it from Pinky no longer turns off the network connection another computer set up on it. Thanks @pseudoyu.

## 2026.1212.8 (2026-12-12)

- When an iPhone's screen reader stops answering for a while, agents are now told after the second failed read that it often comes back within a minute or two, and to wait about 15 seconds before reading again, instead of only seeing a timeout. Thanks @bbnotcode.
- A misspelled field in `rules.yaml` or `apps.yaml` that you edit by hand, such as `id` for `ids`, is no longer passed over silently: Settings › Safety says which line is wrong, and Pinky keeps the rules it had until you fix it. Thanks @pseudoyu.

## 2026.1212.7 (2026-12-12)

- Typing into a long text editor on an iPhone, such as an app's configuration editor, is no longer refused as a password or code field because of what the text in it says. When Pinky does refuse typing there, it now says what made it take the field for one. Thanks @bbnotcode.

## 2026.1212.6 (2026-12-12)

- When an agent cancels a task it handed to Pinky, it is now told at once that the task is cancelled, and can hand over the next one right away. Thanks @pseudoyu.
- When a task an agent handed to Pinky ends before reading the agent's last message, the agent is now told, and can carry the task on. Thanks @pseudoyu.

## 2026.1212.5 (2026-12-12)

- `pinky task run` now also lists the step you approved. It used to be missing when that step was done within about 2 seconds of your answer. Thanks @pseudoyu.

## 2026.1212.4 (2026-12-12)

- When a new agent connects from two windows at once, allowing it on one card now lets both in. The second card used to stay open, and that window kept waiting for it. Thanks @pseudoyu.

## 2026.1212.3 (2026-12-12)

- A scheduled task that runs late, after Pinky starts or the computer wakes, now waits up to 15 minutes for a phone that is busy or in use, instead of being skipped at once. Thanks @pseudoyu.

## 2026.1212.2 (2026-12-12)

- `pinky task` with a command it doesn't know, such as a typo, now says which word it didn't recognize before showing the usage. Thanks @6moran.

## 2026.1212.1 (2026-12-12)

- On iPhone, when an app's text field loses focus as Pinky starts typing into it, the agent is now told so and to type with the on-screen keyboard's keys, instead of being sent to tap the field and type again, which failed the same way. Thanks @SamuelZ12 for reporting it.

## 2026.1211.1 (2026-12-11)

- A scheduled task that comes due while another scheduled task is still running now waits up to 15 minutes for it, as when the phone is busy, and is then skipped as busy. Before, it waited 30 minutes and was reported as skipped because Pinky wasn't running. Thanks @6moran.

## 2026.1210.1 (2026-12-10)

- Pinky no longer quits when you close its window while an agent is sending a message to a task it handed Pinky (`phone_task_steer`) or waiting for one (`phone_task_wait`). Thanks @RubberDuck-OpenSourceTeam.

## 2026.1209.1 (2026-12-09)

- On iPhone, Pinky now also recognizes iOS's own keyboard when it shows numbers, symbols or emoji, so agents no longer see its keys as the app's buttons. Thanks @tangh.

## 2026.1208.9 (2026-12-08)

- Pinky now also finds an agent's command, such as `claude` or `codex`, in Node versions installed with fnm in `~/.local/share/fnm`, where fnm keeps them today, or in `~/Library/Application Support/fnm`, where older fnm kept them on macOS, and with nvm in `~/.config/nvm`. It looks there when your shell's PATH doesn't have the command.

## 2026.1208.8 (2026-12-08)

- With several Node versions installed through nvm or fnm, Pinky now looks for an agent's command, such as `claude` or `codex`, in the newest version first. Before, an older version could come first, such as v20.9.0 before v20.18.0. Thanks @RubberDuck-OpenSourceTeam.

## 2026.1208.7 (2026-12-08)

- In English, the card that asks before a new agent connects now says in plain words what the agent may do once allowed, such as "it can use all apps except blocked ones", instead of "Allowing gives it everything access".
- After you allow a new agent with a narrower choice, such as read-only, the confirmation no longer says the agent can use all apps.

## 2026.1208.6 (2026-12-08)

- Pinky on your Android phone can now let an agent that runs on the phone itself, such as Claude Code in Termux, use the phone: turn on Settings › Agents on this phone › Let agents connect, then paste the command from Copy command for Claude Code into Termux. Pinky asks you before each new agent, and your rules and approvals apply to it. Not yet tried on a real phone. Thanks @Alexisflore.

## 2026.1208.5 (2026-12-08)

- Installing Pinky on the iPhone no longer fails to find the paired iPhone when Xcode, 27.3 for one, lists a phone connected by cable or Wi-Fi without some of its details. Thanks @mycguo.

## 2026.1208.4 (2026-12-08)

- When Pinky isn't running, `pinky devices` now says only once what software this computer lacks for iPhones, instead of again as a log line, and leaves out the other lines meant for Pinky's own log, keeping only warnings. Thanks @6moran.

## 2026.1208.3 (2026-12-08)

- On an iPhone, launching an app, typing and waiting for the screen to settle after a step no longer wait for a screenshot Pinky is taking at the same time, such as the one it keeps for Activity, which over Wi-Fi can take many seconds.
- On an iPhone, screenshots and waiting for the screen to settle no longer stall while Pinky reconnects to the phone's accessibility service, for example when an agent uses the phone again after a pause. Thanks again @fyihang for reporting it.

## 2026.1208.2 (2026-12-08)

- On a Mac, when Add phone › Android says this computer's adb server can't reach phones on your network, Restart adb server… now shows right under that message too: click it, and the message goes away once the server restarts.

## 2026.1208.1 (2026-12-08)

- On an iPhone, agents no longer see some notifications and app switcher cards of blocked apps for up to two minutes when the phone is slow to send its list of apps again.
- On an iPhone, agents starting a task that lists the apps it needs, or reading an app's logs, no longer wait for the phone to send its list of apps again when Pinky already has one, and starting such a task now answers in time when the phone is slow to send that list. Thanks again @SamuelZ12 and @fyihang for the reports.

## 2026.1207.11 (2026-12-07)

- On a Mac, when pairing an Android phone over Wi-Fi, or connecting one by its IP address or through Tailscale, fails because this computer's adb server can't reach your network, Add phone now shows Restart adb server… right under the error: click it, then try again.

## 2026.1207.10 (2026-12-07)

- Android phones whose adb already listens on the network can now be connected by their address: in Add phone, choose Android, then click Connect by IP address. An Android 10 phone switched to Wi-Fi on another computer can be reached this way, for example from a virtual machine without USB, and a phone you removed comes back this way too, without a cable or pairing. Not yet tried on a real phone. Thanks @pigracing for reporting it.
- On an iPhone over Wi-Fi, opening or uninstalling an app by its name no longer waits first for the phone's list of apps, which could take a few seconds. Thanks again @SamuelZ12 for reporting it.

## 2026.1207.9 (2026-12-07)

- You can now make a new agent token: click New token in Settings › Agents › Remote agents. Agents connected over HTTP with the old token are cut off until you give them the new one, and agents that start Pinky on this computer pick it up by themselves.
- When Tailscale Funnel puts Remote agents' address on the internet, Settings › Agents › Remote agents now shows it as a public URL, with a warning and the command that turns Funnel off. Not yet tried with a real Tailscale Funnel.

## 2026.1207.8 (2026-12-07)

- When an agent connects for the first time, its card now waits 5 minutes for you instead of 60 seconds, and its button says Allow, the word the agent uses when it asks you.
- Once you allow a new agent, it connects whenever it comes back, even if it ended its turn before you answered.
- When you click Done to hand the phone back, the step now shows "You handed it back" right away instead of "Allowed, but the agent did not come back for it", and the agent still gets your note and the current screen if it comes back minutes later.
- While an agent waits for you to hand the phone back, the phone stays with it as long as the card is open, even after 10 idle minutes or when the agent's app disconnects between turns. An agent that has to end its turn meanwhile is now told to ask you to tell it once you've handed the phone back.

## 2026.1207.7 (2026-12-07)

- You can now remove an agent in Settings › Agents. Pinky forgets that you allowed it, what it may do and the actions you chose Always allow for it, stops its task if it is using a phone, and asks you again the next time it connects. Its tasks stay in Activity.
- When a phone connected over the network doesn't show up in Pinky, the diagnostics in Send Feedback… now say why: it was removed from Pinky on this computer (or ignored when Pinky found it), or it didn't answer when Pinky asked which phone it is.

## 2026.1207.6 (2026-12-07)

- Checking a model no longer blames the API key when the service refuses the request with HTTP 403, as some services do for countries they don't serve. Pinky now asks you to check that the key may use that model, and that the service takes requests from your region and network.
- When a firewall in front of a model's service answers in its place with a web page, such as Cloudflare's "Access denied", a check and a task that ends in an error now show the page's title instead of the start of its markup.

## 2026.1207.5 (2026-12-07)

- Pinky now uses MyGo 0.11.1, the framework its window is built with, and gets some of its improvements: a triple click selects a whole paragraph, not just one line of it, in text boxes that take several lines, and a drop-down list no longer runs past the window's edge. On Windows, a finger scrolls on a touchscreen, and the installer puts Pinky in a folder of its own when the folder you choose already holds other files. Thanks @pseudoyu.

## 2026.1207.4 (2026-12-07)

- When a phone answers slowly, an agent's `phone_observe` with a screenshot now answers within the call's 45 s and says there was no time for the screenshot and how to get one, instead of ending in an unclear error. `phone_connect` now answers within that time too when the phone isn't back yet, instead of waiting up to about a minute. Thanks @fyihang for reporting it.
- On an iPhone or iPad whose accessibility service doesn't answer, agents are now told why some elements on the screen come without a position, and how to tap them.

## 2026.1207.3 (2026-12-07)

- On Android, Use away from home can now be turned on over a Tailscale connection at the port Wireless debugging shows, so a computer that is never on the phone's network, such as a server or a VM, can set a phone up. A phone that restarted while away can be turned on again the same way: Settings › Phones now offers Turn on again for it, not Turn off. Not yet tried on a real phone.
- Settings › Phones no longer briefly offers Turn on again when a phone set up for Use away from home comes back online, and its words for such a phone after a restart no longer say to turn it on again before you leave, since the phone may be away already.

## 2026.1207.2 (2026-12-07)

- On an iPhone with AssistiveTouch on, an agent's tap on a button partly under the floating button now lands on the part that shows instead of opening AssistiveTouch's menu, and the agent sees the floating button. While the menu is open, Pinky keeps taps and swipes off it and tells the agent where it is and how to close it. Thanks @CharlesDaiii for reporting it.

## 2026.1207.1 (2026-12-07)

- On Android, when an agent working on the background display hands the phone to you, Pinky now first moves its apps to the phone's own screen, so you can finish the step there, such as confirming an install, signing in or entering a code. The rest of the task continues on that screen. Thanks @LumenYoung for reporting it.

## 2026.1206.13 (2026-12-06)

- Unlocking an Android phone from the computer right after it restarts now works on the first try, instead of failing once. Thanks @demystify0137 for reporting and fixing it.
- When Unlock without asking is on and an Android phone has just restarted, Pinky now leaves that first unlock to you, with the unlock card in Needs you, and Unlock without asking stays on for the locks after it instead of ending.
- After an Android phone restarts, Pinky on the phone is used again as soon as the phone is unlocked, also when you unlock it on the phone, instead of up to two minutes later.

## 2026.1206.12 (2026-12-06)

- After Pinky restarts, the phones it has connected to stay on the list, offline until they're back, and show when they were last connected.
- When another program's adb server can't reach phones on your network and nothing is using it, Pinky now restarts it by itself and connects your phones on Wi-Fi again.
- Android phones on Wi-Fi that this computer's adb server can't reach now say so on their page and in the list.
- Their page and Checkup offer Restart adb server…, which asks first, since it disconnects the other phones and programs using the server.
- An iPhone on iOS 27 no longer stays slow after Pinky leaves it idle or quits: Pinky now ends its screen-reading session on the phone properly, and when the connection was cut off (Wi-Fi dropped, the computer slept), it clears the session left on the phone the next time it connects. Thanks @TeamBreakerr for the detailed report and @Jackzigen for the first fix.

## 2026.1206.11 (2026-12-06)

- On an iPhone, screen reads of heavy web pages now come back complete instead of stopping partway: Pinky waits longer for the parts of the page that are slow to answer. Thanks @jryang2026-code for measuring it and for the fix.

## 2026.1206.10 (2026-12-06)

- On an iPhone, screen reads that keep failing on a heavy web page now work again as soon as the agent opens another app, goes to the Home Screen or stops the page's app; before, they could keep failing for minutes. Thanks @jryang2026-code for reporting it.

## 2026.1206.9 (2026-12-06)

- pinky.log, which Help › Send Feedback… attaches, now also records failed update checks, Pinky's updates and the restarts for them, a missing FFmpeg, a menu bar icon, notification or Stop all shortcut that could not be set up, payments a scheduled task could not deny, and apps installed on an iPhone from the computer.

## 2026.1206.8 (2026-12-06)

- An iPad that waits on Wi-Fi to be unlocked is now told to unlock “the iPad” instead of “the iPhone”, in its status line in English, in `pinky devices` and in what agents read.
- When Pinky on your Android phone is signed with another key, so that only a reinstall can update it, Pinky on the computer no longer reinstalls it by itself: the phone's page says why and which of the app's data a reinstall deletes (saved API keys, scheduled tasks, Activity, Memory and settings), and Reinstall asks you first. `pinky companion install` reinstalls it only with `-replace`. For a copy signed with the old public key, the page also says why to reinstall it soon. Thanks @LumenYoung for reporting it.
- On a phone that reports the app's signature in an unusual form, as Android previews may, Pinky on the phone is no longer taken for a copy signed with another key: Pinky on the computer reads the app's certificate on the phone and updates it in place, keeping its data.
- Before removing the old copy, Pinky now checks that the phone takes the new one, and it no longer offers the reinstall on a phone that refused installs over USB. If the new copy still doesn't install, the phone's page says that Pinky was removed from the phone with its data, and how to install it again.
- When your phone has a newer Pinky signed with another key, such as one built from newer source, Pinky on the computer offers no reinstall and removes nothing. The phone's page, its Checkup and `pinky companion install` say how to switch to the one Pinky carries: uninstall Pinky on the phone, then click Install.
- After a reinstall, the note that the app's data was deleted now stays on the phone's page until you close it, and a Reinstall that turns out to update Pinky on the phone in place says that its data was kept.
- pinky.log now records every install, update and reinstall of Pinky on an Android phone, automatic ones and `pinky companion install` included: what was there before, what Pinky carries, what happened (with the phone's refusal code) and how long it took.

## 2026.1206.7 (2026-12-06)

- Agents working read-only can now type into Proton Mail's search box on Android, and into other search boxes that don't say they are one but have a "Close search" button beside them or a heading such as "Recent searches" on the page. Thanks @LumenYoung for reporting it.

## 2026.1206.6 (2026-12-06)

- If you use Pinky on your Android phone to do tasks by itself and it happens to be restarting, for example after a crash, Pinky on the computer no longer turns off its accessibility service: it now waits a few seconds for the app to answer first.
- When you click Update on an Android phone's card while an agent works on that phone, the agent's steps now wait until the update is done instead of reaching the app while it is being replaced.
- When Pinky on the computer has to reinstall Pinky on your Android phone because the installed app was signed with another key, its notice and What's new now say that this deleted the app's data on the phone, such as saved API keys, scheduled tasks and Activity.

## 2026.1206.5 (2026-12-06)

- If you use Pinky on your Android phone to do tasks by itself, updating it from the computer no longer turns off its accessibility service, so you no longer have to turn it back on after each update. This holds for automatic updates and for Update on the phone's card. Thanks @LumenYoung for reporting it.

## 2026.1206.4 (2026-12-06)

- On an iPhone over Wi-Fi, a screen read that comes a while after the last one no longer takes two seconds or more to get the screen's picture: Pinky now keeps the video's latest picture at hand. Thanks again @SamuelZ12 for the logs.

## 2026.1206.3 (2026-12-06)

- On an iPhone showing a web page or the keyboard, screen reads no longer stop every 30 seconds or so to check the phone's processes. Thanks again @SamuelZ12 for reporting slow reads.
- Listing and opening apps on an iPhone waits less, especially over Wi-Fi: Pinky now asks the phone only for the app details it uses.

## 2026.1206.2 (2026-12-06)

- On a Mac, text read from the screen's picture is now much more accurate on phones set to Korean, Russian, Thai, Arabic, Vietnamese, French, German and many other languages: Pinky reads it in the phone's own language first, when your version of macOS can read that language. Thanks @waggunet for reporting it.

## 2026.1206.1 (2026-12-06)

- On an iPhone over Wi-Fi, screen reads no longer stop every 30 seconds or so to wait for the phone's list of apps, which made some of them a second or so slower. Thanks @SamuelZ12 for reporting it.

## 2026.1205.8 (2026-12-05)

- Agents can do more in one `phone_batch` call: a step can find the element it acts on by its text, run only when some text shows or doesn't, or when a switch is on or off, swipe until some text appears, or wait for some text. Every step still goes through your rules and approvals, and the batch stops at a step that can't find what it looks for. Thanks @zerone0x for suggesting it.

## 2026.1205.7 (2026-12-05)

- On iPhones with iOS 27 or later, steps such as a tap that opens or closes a page now end sooner: about 0.6 s after the screen stops changing, where they took up to 1.5 s. Pinky now tells from the screen's picture itself that it holds still, not only from the sizes of the video's frames. Thanks @CharlesDaiii for reporting it.

## 2026.1205.6 (2026-12-05)

- On an iPhone over Wi-Fi, screen reads no longer wait 2.5 s for a picture while something on the screen keeps moving, such as a video playing in a feed. Thanks @SamuelZ12 for reporting it.

## 2026.1205.5 (2026-12-05)

- Diagnostics attached to feedback now also take out IPv6 addresses written in their short form, with "::", such as a phone's address on Wi-Fi.

## 2026.1205.4 (2026-12-05)

- Diagnostics attached to feedback no longer name the app that was open on an iPhone: the log lines of slow screen reads sometimes did.

## 2026.1205.3 (2026-12-05)

- The log of a slow iPhone screen read now also says when each step of the read finished, so it shows which step the read waited for.

## 2026.1205.2 (2026-12-05)

- When an iPhone takes a second or more to read its screen, Pinky's log now says how long each part of the read took (at most once every 15 s), so a report of slow reads that comes with the log shows where the time goes.

## 2026.1205.1 (2026-12-05)

- App logs, crash reports and error messages that Pinky cuts short no longer end in a garbled character when they aren't in English. Thanks @6moran.

## 2026.1204.9 (2026-12-04)

- On iPhones with iOS 27 or later, fewer steps wait the full 3 s: some swipes and slow drags now end once the screen holds still, and a tap or typing on a screen that never stops changing, such as a video or a live page, ends after about 1.5 s with `settle: live`. Over Wi-Fi, launching an app no longer counts as done before the app shows. Thanks @CharlesDaiii for reporting it.
- With Pinky on the iPhone, and on iOS Simulators, agents no longer see each item of a menu twice, once as a button without a name.
- Agents no longer see text read from the screen's picture that only repeats, with misspellings, what a button or label already says, or icons read as stray characters.
- With Pinky on the iPhone, and on iOS Simulators, agents no longer see a web page's buttons under a menu or sheet an app opened over it, where a tap would have chosen a menu item instead.
- With Pinky on the iPhone, and on iOS Simulators, agents that open a web link while Safari isn't running now see the page instead of Safari's toolbar alone.

## 2026.1204.8 (2026-12-04)

- With Pinky on the iPhone, and on iOS Simulators, agents that open an app that wasn't running now see its first screen instead of an empty screen while the app starts.

## 2026.1204.7 (2026-12-04)

- When an iPhone with iOS 27 or later sends no live picture, its Checkup, and the report sent with Help › Send Feedback…, now also say whether any video reached the computer and, if Pinky dropped it, why. Thanks @zyl14785792799-jpg for reporting it.

## 2026.1204.6 (2026-12-04)

- With Pinky on the iPhone, and on iOS Simulators, agents no longer see some buttons twice, such as the microphone in a search field or beside the keyboard.

## 2026.1204.5 (2026-12-04)

- On iPhone, a row partly under the navigation bar, the status bar or a floating search bar now shows agents only the part a tap reaches, or nothing when too little of it does, so tapping it no longer lands on the bar.
- On Android, a list row that the app's own bottom bar or floating button partly covers now shows agents only its visible part, or not at all when too little of it shows, so tapping it no longer presses the button on top, such as Post.
- In chat apps, a message field whose channel or contact name has a search word in it, such as Slack's "Message #find-a-job", is no longer taken for a search box: agents working read-only can no longer type into it, pressing Enter there asks you first when "Ask before payments, messages and deletions" is chosen in Settings › Safety, and when the chat shows prices, its Send button counts as sending a message rather than as a payment.

## 2026.1204.4 (2026-12-04)

- When an iPhone with iOS 27 or later already has a developer disk image another tool mounted, Pinky now takes it off before mounting its own. If something still stands in the way, Add phone says what to do (quit other iPhone tools, then restart the iPhone) instead of showing the phone's error and trying again every 30 seconds. Thanks @upcsyq for reporting it.

## 2026.1204.3 (2026-12-04)

- On iPhone, Pinky now recognizes iOS's own keyboard in more apps, so agents no longer see its keys as the app's buttons, or what the keyboard covers. Thanks @Jimmy-PM for reporting it.

## 2026.1204.2 (2026-12-04)

- Agents working read-only can now type into WeChat's search box on iPhone. Thanks @Jimmy-PM for reporting it.
- In chat apps, a message that mentions search, such as "Did you find it?", no longer makes Pinky take its field for a search box. With "Ask before payments, messages and deletions" chosen in Settings › Safety, sending such a message with Enter now asks you first, and agents working read-only can no longer type into its field.

## 2026.1204.1 (2026-12-04)

- On iPhone, a row that an app's own bar or floating button partly covers, or that reaches past the edge of its list, now shows agents only its visible part, or not at all when too little of it shows, so tapping it no longer hits the bar on top: in rednote's note editor, such a tap could post the note. Thanks @CharlesDaiii for reporting it.

## 2026.1203.5 (2026-12-03)

- With Settings › Phones › Restart device service without a password on, when Pinky is already bringing back an iPhone the Mac lost on Wi-Fi, an agent's next step now waits for the iPhone to come back instead of telling the agent to try again in a minute.
- When an iPhone the Mac lost on Wi-Fi comes back just as an agent connects to it, the agent now waits for the iPhone instead of rarely being told it is offline.

## 2026.1203.4 (2026-12-03)

- On Android, when the background display an agent works on closes by itself while the phone stays connected, Pinky now opens a new one at the agent's next step instead of failing every screen read with "no display". If it closes again in the same task, the task moves to the phone's own screen. Thanks @haoxueren for reporting it.
- On Android 11 and later, pictures an agent copies to the phone's Pinky folder now show up in its gallery and photo pickers right away, as they already did on Android 10 and earlier. Thanks @haoxueren for reporting it.

## 2026.1203.3 (2026-12-03)

- Pinky now reminds agents that when another of their tools can do a step directly, such as the app's own MCP server, they should use it instead of tapping through the app on your phone, unless you asked for that step on the phone.

## 2026.1203.2 (2026-12-03)

- With an iPhone on Windows, looking at its screen or opening an app no longer fails once after the phone drops a connection that has gone quiet: Pinky connects again and tries once more, as it does on a Mac. This works with Windows in any language.

## 2026.1203.1 (2026-12-03)

- `pinky decide`, which answers approvals while Pinky runs fake phones for testing (`pinky daemon --fake`), now refuses a decision it doesn't take and lists the ones it does, where a typo used to be passed on and fail with an unrelated error. It exits with status 2 for that and for a missing word, as Pinky's other commands do. Thanks @6moran.

## 2026.1202.2 (2026-12-02)

- `pinky helper` now exits with status 2 instead of 1 when its command line is wrong, as Pinky's other commands do, so a script can tell a mistyped command from an install that failed. A flag it doesn't take is reported once instead of twice. Thanks @6moran.

## 2026.1202.1 (2026-12-02)

- On some Android phones, the Xiaomi Mi 10 Pro among them, screenshots, the live picture and recordings now show the phone's own colors; vivid colors used to look off. Thanks @Sdky for reporting it.
- Screenshots Pinky takes from a phone's video, when an Android phone works in the background or an iPhone is connected over Wi-Fi, are no longer slightly darker than the phone's own.
- PNG screenshots Pinky saves are now marked as sRGB, as the phone's own screenshots are.

## 2026.1201.1 (2026-12-01)

- When an iPhone says its screen is upright while the app in front is in landscape, Pinky now reads the screen the way the app shows it, so elements are where they appear. Taps and swipes are refused with the reason instead of landing in the wrong place, and work again once the iPhone is held upright. Thanks @getdatasurge for reporting it.
- Pinky's log now records what an iPhone says about its screen when that disagrees with the app in front, and when Pinky can't read it, so a report sent with Help › Send Feedback… shows why.

## 2026.1130.2 (2026-11-30)

- After an Ask Pinky task ends with Pinky's reply, you can quote part of the reply to follow up on it: select it, right-click and choose Quote, then add your words or just press Continue. You can quote several passages and remove any of them. Thanks @UFOyyds for the idea.

## 2026.1130.1 (2026-11-30)

- `pinky`, `pinky update`, `pinky daemon` and `pinky mcp` now report a flag they don't take once and exit with status 2, as Pinky's other commands do, instead of printing the error twice and exiting with 1. Thanks @6moran.

## 2026.1129.3 (2026-11-29)

- Unlock without asking can now last 12 or 24 hours, besides 1, 4 and 8, and when it ends the next day it says so: "Until 09:30 tomorrow". Thanks @Sunday2014 for the idea.

## 2026.1129.2 (2026-11-29)

- On Windows, when Claude Desktop isn't set to open Pinky's extension file, as with its Microsoft Store version, Connect now shows Pinky.mcpb in File Explorer and says to drag it into Claude Desktop's Settings › Extensions, instead of saying the extension opened in Claude Desktop. Thanks @jinxinkai for reporting it.

## 2026.1129.1 (2026-11-29)

- Ask Pinky, and Pinky on Android and iPhone, now read the notes learned in an app when a task first opens that app, instead of at the start of every task. Tasks that never open the app leave those notes out, and a task has room for more of your notes. Thanks @2907727365 for the question.
- When you continue a task that stopped or failed while waiting for the model, Pinky no longer sends the model an app's guide a second time.
- When an agent reads a phone's network traffic, a body Pinky can't decompress (br or zstd) now shows as one line with its size, encoding and type, instead of compressed bytes that read as noise. Thanks @pseudoyu.
- Bodies compressed with deflate now show when an agent reads a phone's network traffic. Before, they often came back empty, with no word why. A gzip or deflate body that doesn't decompress now shows its size and encoding instead of nothing.

## 2026.1128.4 (2026-11-28)

- With Update automatically on, Pinky no longer restarts for an update while a phone has Unlock without asking on, which ended it before the time you picked. It updates once the time is up or you click End. Thanks @Sunday2014 for reporting it.

## 2026.1128.3 (2026-11-28)

- On an iPhone on iOS 27 whose accessibility service is stuck, and on one on iOS 17.4 to 26 without Pinky on the iPhone, Pinky no longer takes Face ID's prompt, an alert or a notification over an app for the home screen, so it no longer takes screenshots of, reads or records an app you blocked beneath them.

## 2026.1128.2 (2026-11-28)

- On an iPhone, a password shown in plain text, such as after you tap "Show" on a web page, now stays masked in Activity, approvals, history and pictures, and Pinky asks before an agent types into that field as it does for any password field. Thanks @pseudoyu.
- When Pinky on your phone starts a task right after another, the task screen no longer shows the earlier task's steps, and a task that couldn't start no longer shows the one before it as "Couldn't start" in Activity. Thanks @pseudoyu.

## 2026.1128.1 (2026-11-28)

- When the accessibility service of an iPhone on iOS 27 gets stuck and Pinky can no longer read its screen, Pinky now says so: agents are told to ask you to restart the iPhone, the only known fix (restarting Pinky or reconnecting the iPhone doesn't help), and the iPhone's Checkup has a new "Reading the screen" item. Thanks @checkmatee1 for reporting it.
- When Pinky can't read an iPhone's screen and can't tell which app is in front, it no longer takes the screen for the home screen, so it no longer takes screenshots of, reads or records an app you blocked then.

## 2026.1127.5 (2026-11-27)

- Preparing iOS Simulators now works with Xcode 26.2 and 26.3: building WebDriverAgent for them used to fail over a file those versions of Xcode don't have. Thanks @lxxself for reporting it.

## 2026.1127.4 (2026-11-27)

- Pinky no longer restarts an iPhone's live picture while the phone's screen stays still. These restarts also slowed down the agent's next screen read. Thanks @SamuelZ12 for reporting it.

## 2026.1127.3 (2026-11-27)

- iPhones on iOS 16 to 17.3 now work with Pinky over a USB cable. On iOS 16, open Add phone › iPhone on a Mac with Xcode and click Install Pinky on the iPhone; when the Mac has no developer disk image for the phone, choose Download there to get one from a third-party mirror. On iOS 17.0 to 17.3, which hasn't been tried on a phone yet, start WebDriverAgent from Xcode yourself as the README describes. Thanks @jiangdada6.

## 2026.1127.2 (2026-11-27)

- When your Mac is on the iPhone's own Personal Hotspot, where the Mac's device service can't reach the iPhone, Pinky now connects to the iPhone over the hotspot by itself, and shows it as Lost on its hotspot only when the iPhone doesn't answer there either. Thanks @SamuelZ12 for reporting it.

## 2026.1127.1 (2026-11-27)

- `pinky token -h`, `pinky quit -h` and `pinky companion -h` now say what the command does and exit with status 0 (`pinky companion -h` used to fail). A word or flag these commands don't take, or `pinky companion` without `install`, now gets the reason and exit status 2, as in `pinky devices`; `pinky token` and `pinky quit` used to ignore extra words. Thanks @6moran.

## 2026.1126.8 (2026-11-26)

- You can now let Pinky unlock a phone for agents' tasks without asking each time, for 1, 4 or 8 hours: turn on Unlock without asking for the phone in Settings › Phones or in the ⋯ menu under its picture, and confirm once. It needs the phone's PIN saved and Unlock from this computer on in Settings › Safety. Thanks @ayu2210 for the idea.
- While it is on, Pinky enters the PIN only when a step of a running task finds the phone locked, never for a scheduled task at its set time, and each unlock shows in the task's Activity. The PIN stays in Pinky's memory only. It ends when the time is up, when you click End on the strip under the phone's picture, when Pinky quits or the PIN changes, and at once if the phone doesn't accept the PIN.

## 2026.1126.7 (2026-11-26)

- When a task can't move an iPhone to Pinky on the iPhone, Pinky moves it back to CoreDevice, and the task's step now waits until the phone is back there instead of failing as offline. Thanks @pseudoyu.

## 2026.1126.6 (2026-11-26)

- With Pinky on the iPhone, opening an app that turns the screen, such as Settings over a landscape game, no longer reports the screen settled halfway through the turn, while elements were still in the wrong places and taps on them could miss.
- With Pinky on the iPhone, the text read from the screen right after switching between a landscape and a portrait app no longer comes from the app before it.
- With Pinky on the iPhone, elements no longer get new numbers on a screen that hasn't changed.
- A batch of steps no longer says that an element still on the screen is not on the screen anymore.
- A batch of steps now stops at a tap that left its switch or checkbox as it was, instead of going on with the steps after it.
- With Pinky on the iPhone, an iPad back on its home screen is now seen as the Home Screen, and no longer said to show a keyboard.

## 2026.1126.5 (2026-11-26)

- `pinky update`, `pinky mcp` and `pinky daemon` now refuse a word they don't take, as `pinky devices` does: they say which word and exit with status 2, instead of ignoring the word and every flag after it. `pinky update now --check` could install the update it was only asked to look for, and `pinky mcp stdio --fake` could start Pinky with the real phones instead of the fake ones. Thanks @pseudoyu.

## 2026.1126.4 (2026-11-26)

- When you watch a task's recording in Activity, Pinky now scales the picture down smoothly too, as it does the phone's screen, so thin lines and text no longer break up. The difference shows on displays that aren't high-resolution, and on any display for recordings kept at Original size (Settings › Privacy › Recording size).

## 2026.1126.3 (2026-11-26)

- When Pinky shows a phone's screen small, as in a narrow window from Open in a window or in All phones, it now scales the picture down smoothly, so thin lines and text no longer break up. The difference is largest on displays that aren't high-resolution. Thanks @QFinn-Penguin for reporting it.

## 2026.1126.2 (2026-11-26)

- `pinky devices` now refuses a word it doesn't take, such as a phone's name: it says which word and exits with status 2, instead of ignoring the word and every flag after it (`pinky devices pixel-9 --json` printed the table and exited 0). A flag it doesn't have is reported once and also exits 2, and `pinky devices -h` prints the command's usage. Thanks @6moran.

## 2026.1126.1 (2026-11-26)

- When your Mac is on the iPhone's own Personal Hotspot and its device service can't reach the iPhone, Pinky now shows it as Lost on its hotspot and says to plug it in with a cable or to connect the Mac and the iPhone to the same other Wi-Fi network, instead of offering Restart device service…, which doesn't help there. Thanks @SamuelZ12 for reporting it.
- With Settings › Phones › Restart device service without a password on, Pinky no longer restarts the device service every 5 minutes for an iPhone that a restart didn't bring back, which disconnected every iPhone and iPad on the Mac each time: after one restart that doesn't help, it leaves the phone to you until the Mac lists it again. Restart device service… still works.

## 2026.1125.9 (2026-11-25)

- An iPhone app with a specially crafted Info.plist can no longer make Pinky quit when an agent asks to install it. Pinky now refuses an app whose Info.plist or provisioning profile is larger than 1 MB; real ones are tens of kilobytes. Thanks @pseudoyu.

## 2026.1125.8 (2026-11-25)

- A phone's own window, opened with Open in a window, now has no title bar or menu bar, only the phone's screen and the bar with its keys under it. Drag the window by an empty part of that bar, and close it with the × at the end of the bar or ⌘W (Ctrl+W on Windows and Linux). Thanks @QFinn-Penguin for the idea.

## 2026.1125.7 (2026-11-25)

- Installing an Android app whose resource table is damaged no longer makes Pinky quit. Thanks @pseudoyu.
- When a phone waiting for you to finish a step becomes ready, an agent's request that arrives at that moment now waits for the phone instead of rarely being told it is offline.

## 2026.1125.6 (2026-11-25)

- On Android, a password you or the app show with "Show password" now stays masked in Activity, approvals, history and pictures, and Pinky asks before an agent types into that field as it does for any password field.

## 2026.1125.5 (2026-11-25)

- When an agent hands Pinky a task without naming a phone, Pinky now picks the phone the agent would get by connecting: the one online, or else one waiting for you to finish a step. A phone found on Wi-Fi that you haven't confirmed as yours is never picked or shown to agents.
- Pinky now also clears passwords and codes it masked from the free space of its history file, so no old copy stays on disk.
- Reconnecting or removing Codex no longer deletes the comments after Pinky's section in Codex's config.toml, and Pinky now reads a config.toml that starts with a byte order mark.
- On a Mac, Pinky builds its iPhone app only from the kit made for its own release, and downloads the kit again when the copy it has doesn't match.

## 2026.1125.4 (2026-11-25)

- When no phone is online, agents now hear why: each paired phone with its status, such as Not seen on Wi-Fi, and what usually causes it, so they can tell you what to check.
- Pinky masks typed passwords and codes in more places: a field named after its code, a batch of steps that types a password, the approval card of a hidden passcode keypad, and a typing step that fails.

## 2026.1125.3 (2026-11-25)

- You can now let agents type passwords and one-time codes that their task gives them on your phones, for signing in with test accounts: turn on Settings › Safety › Allow passwords on phones. Pinky asks you each time, unless you always allow it in that app, and never types a phone's own passcode.
- Passwords and codes typed into sign-in fields now show as •••••• in Activity, approvals, history and exports, on virtual phones too, and Pinky masks the ones that earlier versions kept.

## 2026.1125.2 (2026-11-25)

- On a Mac, Settings › Phones › Restart device service without a password lets Pinky bring back an iPhone that macOS loses on Wi-Fi by itself while a task uses it, instead of asking for your administrator password each time. It is off by default; turning it on or off asks for the password once.

## 2026.1125.1 (2026-11-25)

- On an iPhone left on Automatic with Pinky on the iPhone installed, a task that opens the Camera now moves to Pinky on the iPhone, so the camera no longer shows black. A scan inside another app, such as WeChat, still needs the agent to ask for that connection.

## 2026.1124.11 (2026-11-24)

- Opening an app on an iPhone no longer fails when the connection to the phone drops for a moment, for example right after another tool installed an app: Pinky tries again by itself.
- On an iPhone, opening an app while a notification banner comes in no longer marks all of the app's buttons and text as missing from the screenshot.
- Agents in read-only mode can now stop a development build of an app (a debug build on Android, a development-signed build on iPhone), so they can restart an app they are testing. Installing and uninstalling are still refused.

## 2026.1124.10 (2026-11-24)

- Reading an iPhone app's logs no longer brings back mostly system lines caused by Pinky reading the screen, so the app's own lines show up again. The result says how many lines were left out.

## 2026.1124.9 (2026-11-24)

- An iPhone nobody is watching in Pinky can now turn its screen off. Pinky stops a phone's live picture while its window is hidden, minimized or covered, and a locked iPhone's page shows its last picture until you point at the screen. Thanks @tangh.

## 2026.1124.8 (2026-11-24)

- An Android phone connected over Wi-Fi that has only a software H.265 encoder now sends its picture in H.264. Before, its picture came out small and blurry, and an Android 13 emulator could run out of memory. Thanks @YuHoYe.

## 2026.1124.7 (2026-11-24)

- When the phone's picture in Pinky freezes because the video decoder on the computer stops responding (seen on Windows after tapping an iPhone's recent apps button in the mirror), Pinky now notices within a few seconds and opens the picture again, decoding in software. Thanks @longzhonguo for reporting it.

## 2026.1124.6 (2026-11-24)

- Connecting or removing Codex in Settings › Agents no longer deletes a comment written right above the next table in Codex's `config.toml`. Thanks @pseudoyu.

## 2026.1124.5 (2026-11-24)

- Connecting or removing Codex in Settings › Agents now works when Codex's `config.toml` has prompts with triple quotes or table names with `#` or brackets. Thanks @yuearc.

## 2026.1124.4 (2026-11-24)

- When an iPhone's mirror stops showing new pictures while the phone keeps working, for example after a permission alert, Pinky now notices within a few seconds and restarts the picture by itself, without restarting Pinky. Thanks @longzhonguo for reporting it.

## 2026.1124.3 (2026-11-24)

- When the live picture of an iPhone stops moving while the phone keeps changing, Pinky now notices and brings the picture back by itself, and notes it in its log for feedback. Thanks @longzhonguo for reporting it.

## 2026.1124.2 (2026-11-24)

- An iPhone's tile in All phones now says **Not live** when it shows the phone's last picture instead of its live screen, so it no longer looks like the mirror froze. Open the phone's page to watch it live.

## 2026.1124.1 (2026-11-24)

- On some Android phones, such as the Honor 9X, a touch on the phone's window in Pinky now lands where you made it, not off toward the top left. Thanks @longzhonguo for reporting it.

## 2026.1123.6 (2026-11-23)

- Reading on with the continuation of a long list on a web page no longer stops right away saying content may have been skipped, when the screen showed many lines. Thanks @pseudoyu.

## 2026.1123.5 (2026-11-23)

- On Android, Pinky can now be your phone's digital assistant app (Settings › Apps › Default apps), so holding the power button or using the assistant gesture asks Pinky about what's on the screen. Thanks @Aoufgo for suggesting it.
- Asking about the screen from the floating button no longer sometimes reads Pinky's own panel instead of the app behind it.

## 2026.1123.4 (2026-11-23)

- Reading a long list on a web page with bullets no longer returns some rows twice or stops partway saying content may have been skipped. Thanks @pseudoyu.
- Reading a long list on a web page no longer ends saying content may have been skipped when it reached the bottom, and reading back up no longer repeats rows. Thanks @pseudoyu.

## 2026.1123.3 (2026-11-23)

- On Android, when the app an agent works in on the background display closes (Back from its first screen, or a crash), the task now stays on that display instead of moving to the phone's own screen. Thanks @pseudoyu.

## 2026.1123.2 (2026-11-23)

- `pinky devices --json` now prints an empty list (`[]`) instead of `null` when there are no phones, whether or not Pinky is running. Thanks @6moran.

## 2026.1123.1 (2026-11-23)

- With a free Apple ID, Pinky on the iPhone now waits for LocalDevVPN in its setup: it links to it in the App Store, shows the Tunnel IP and Device IP to enter, and tells you when LocalDevVPN is off or set to the wrong address. Thanks pepper on Discord for reporting it.
- After Install Pinky on the iPhone installs the lighter app for a free Apple ID, Pinky shows how to set up LocalDevVPN on the phone.

## 2026.1122.9 (2026-11-22)

- On an iPhone connected through Pinky on the iPhone, a screen whose elements take the phone too long to give (such as a long list in some apps) no longer makes every call fail: Pinky reads its text from a picture instead, and reads that app faster for the next few minutes.
- Taps and swipes on such a screen now say they reached the phone instead of ending as uncertain.
- Opening an app that needs Pinky on the iPhone no longer makes the agent's call time out while the phone moves there.

## 2026.1122.8 (2026-11-22)

- Agents can now read a list on web pages that show no list, such as a bank's statement page on iPhone: Pinky scrolls the page's content and says which part it read.
- On a phone that reads its screen slowly, reading a list now ends with what it read so far and a way to continue, instead of an error, and each continuation gets further down the list.
- Continuing a list read no longer repeats lines that were already read.

## 2026.1122.7 (2026-11-22)

- When an agent's task waits for an iPhone the Mac lost on Wi-Fi, Pinky now shows it in Needs you with Restart device service and sends a notification, so someone nearby can bring the phone back.
- Agents are told that only someone at the computer can bring back an iPhone the Mac lost on Wi-Fi, so a scheduled run nobody watches stops or uses another phone instead of waiting 15 minutes.

## 2026.1122.6 (2026-11-22)

- Files whose names start or end with a space now copy to and from Android phones as they are, instead of stopping the copy or replacing another file. Thanks @pseudoyu.
- Typing a tailnet address for an Android phone that doesn't answer there now says the address can't be reached, instead of sometimes showing a timeout from Pinky's own adb connection.

## 2026.1122.5 (2026-11-22)

- With the Assistant open on an Android phone, Pinky no longer tells the agent that an app with a blank name came to the front, and no longer refuses its next action for it. Thanks @pseudoyu.

## 2026.1122.4 (2026-11-22)

- With the Assistant open on an Android phone, Pinky no longer tells the agent that the app behind it is hidden from accessibility. Thanks @pseudoyu.

## 2026.1122.3 (2026-11-22)

- On phones that keep an app's screen from accessibility services, such as WeChat on ColorOS 17, Pinky now names the app and reads its text by OCR, and tells the agent why it gets text only. Screenshots of the app follow its rules, as for any other app. Thanks @ECxiaozong for reporting it.

## 2026.1122.2 (2026-11-22)

- `pinky <command> -h`, `--help` and `help` now print the usage and exit with status 0 instead of 2 (1 for `pinky helper`), so scripts no longer take asking for help as a failure. `pinky task` with a missing or wrong subcommand still exits with 2. Thanks @6moran.

## 2026.1122.1 (2026-11-22)

- Opening a background display on an Android phone reached over a slow network, such as Tailscale, no longer times out: Pinky now copies its screen helper to the phone once instead of every time. Thanks @garryforreg for reporting it.

## 2026.1121.10 (2026-11-21)

- Typing a tailnet address for an Android phone now works when the phone reaches the tailnet through a VPN app that runs Tailscale itself, such as sing-box, instead of saying the address isn't on the phone's VPN. Thanks @crown3 for reporting it.

## 2026.1121.9 (2026-11-21)

- Routing an Android phone over the cable now works when another app on the computer uses Pinky's proxy port, and Settings › Phones names the port when one is taken.
- A page that keeps reconnecting to a banking or payment site now shows as one line in the phone's network traffic, with how many times it connected, and it shows up right away.

## 2026.1121.8 (2026-11-21)

- The Android steps for reading network traffic now include Encryption & credentials on the way to installing Pinky's certificate, and the steps to remove it now go to Trusted credentials › User: removing it from User credentials alone can leave the phone still trusting it.

## 2026.1121.7 (2026-11-21)

- When an Android phone connected by address never comes online, Pinky now says so every time, instead of sometimes showing a bare time-out error on a busy computer.

## 2026.1121.6 (2026-11-21)

- An agent that asks Pinky to run a task just as Pinky starts is no longer told that tasks run only while Pinky's window is open. Thanks @pseudoyu.

## 2026.1121.5 (2026-11-21)

- Typing a tailnet address by hand for an Android phone now says this computer can't reach the phone there when something answers at that address but the phone doesn't, instead of asking you to connect the phone. Thanks @pseudoyu.

## 2026.1121.4 (2026-11-21)

- Pinky now quits when it is told to stop (SIGTERM or Ctrl-C) just as it starts, instead of staying open until it is killed. Thanks @pseudoyu.

## 2026.1121.3 (2026-11-21)

- When another app comes to the front on the phone without the agent opening it (on an iPhone, for example, because you opened it yourself), the agent is now told, and its next tap or typing isn't sent into that app.
- Use away from home on Android can now take a tailnet address you enter, for a computer that reaches your tailnet without the Tailscale app (such as a proxy with a Tailscale outbound): click Enter address… under Use away from home. Thanks @crown3 for the idea.

## 2026.1121.2 (2026-11-21)

- `pinky -help` now prints the help and exits successfully, like `pinky -h` and `pinky --help`. Thanks @6moran.

## 2026.1121.1 (2026-11-21)

- Unlocking an iPhone or iPad with Touch ID from the computer now taps "Use Passcode" on its Touch ID prompt, so the passcode can be typed. Thanks @1zyao for the report.

## 2026.1120.1 (2026-11-20)

- The web mirror in Safari no longer stays on "Connecting" while the phone's screen doesn't change. Thanks @pseudoyu.

## 2026.1119.7 (2026-11-19)

- On an iPhone, reading a screen while the phone is slow to answer (a long list in a mini-program or web page) no longer comes back with only a few elements: Pinky uses the screen the phone just sent or reads it again, and says "partial" when some elements may still be missing.
- On an iPhone, text in a web page that has just scrolled into view is no longer left out of the screen read.
- On an iPhone, a web page no longer jumps back to its top when Pinky reads it while the phone's accessibility service is not answering.
- Unlocking an iPhone from the computer now finds the passcode keypad even when the phone's accessibility service is not answering.

## 2026.1119.6 (2026-11-19)

- A scheduled task set for a time the clocks skip when daylight saving time starts now runs just after they move forward, instead of an hour early, and no longer makes another time that day get skipped.

## 2026.1119.5 (2026-11-19)

- A phone you remove while it is plugged in, such as an iPhone charging from the computer, now stays off the list until you unplug it and plug it in again, instead of coming straight back.

## 2026.1119.4 (2026-11-19)

- An action you had allowed that was under way when Pinky crashed or was force-quit no longer shows "Waiting for you" in Activity for ever: the next start marks it as one that may have happened.

## 2026.1119.3 (2026-11-19)

- On Android, Pinky can now read a page that never stops changing, such as a rewards page with live counters: it says the screen is still changing, reads the text from a screenshot, and returns screenshots there, instead of failing.
- On such pages, Back, Home and Recents work again, and Home works even when the screen cannot be read at all.

## 2026.1119.2 (2026-11-19)

- An approval that was waiting for you when Pinky crashed or was force-quit no longer shows "Waiting for you" in Activity for ever: the next start marks it withdrawn.

## 2026.1119.1 (2026-11-19)

- A task that was running when Pinky crashed or was force-quit no longer shows in Activity as running for ever: the next start ends it as failed at its last step, and Export all includes it.

## 2026.1118.5 (2026-11-18)

- Add phone now names the iPad on the iPhone card, "iPhone / iPad", so it is clear where to add an iPad.

## 2026.1118.4 (2026-11-18)

- On Windows, reading a phone's network traffic no longer leaves out a request the phone made right after you handed it back to the agent.

## 2026.1118.3 (2026-11-18)

- Agents can now read the web requests a phone makes during their tasks, through Pinky's own proxy. It is off for every phone until you turn on "Read network traffic" in Settings › Phones and set the phone up there. Pinky asks you first in each task, hides passwords and tokens, and never decrypts banking, payment, brokerage or password-manager apps.

## 2026.1118.2 (2026-11-18)

- Pinky no longer takes your iPhone's camera and microphone while nobody is using it: it shares the iPhone's screen only while you watch the phone in Pinky or an agent works on it, so the camera and voice input keep working.
- When an app on the iPhone is using the camera or microphone, the mirror now says so, and agents are told to ask you to free them.

## 2026.1118.1 (2026-11-18)

- A Simulator or an emulator now says "Simulator" or "Emulator" under its name in the sidebar, so it no longer looks like a second copy of your own phone.
- An Android TV in standby (or any phone whose screen is off without a lock screen) now shows "Screen off" on its mirror instead of seeming to connect forever; click the mirror to turn the screen on.
- Typing on an iPhone in an app that shows a web page no longer asks to approve a different app for tasks limited to chosen apps.

## 2026.1117.4 (2026-11-17)

- When Pinky starts hidden on macOS, a window that opens by itself for an approval no longer takes the keyboard, so a stray Return can't answer it.
- The floating panel now leaves room for the whole list of apps when you choose "Only the apps I choose" for a new agent.
- The Tasks box's buttons now wrap in a narrow window instead of running past the box.

## 2026.1117.3 (2026-11-17)

- Choosing "Only the apps I choose" when an agent first connects no longer hides Deny and Approve in the floating panel.

## 2026.1117.2 (2026-11-17)

- Long-pressing a payment app's icon on the home screen (PayPal, Alipay) no longer asks for a payment approval.
- Pinky now taps and reads the screen correctly on the iPhone Duo's inner display.

## 2026.1117.1 (2026-11-17)

- You can now choose where task recordings are saved, in Settings › Privacy › Recordings folder, for example on an external disk. New recordings go there; earlier ones stay where they are and still play. Use Pinky's folder switches back.
- While the chosen folder is missing (a disk that isn't plugged in) or can't be written, recordings go to Pinky's own folder, and Settings says when the folder is missing. Pinky won't take a folder inside its own recordings folder, even through a link, and says why.
- Recordings of tasks you delete are removed from the chosen folder too, also when the disk was unplugged or read-only at the time: Pinky removes them once it can. Delete all activity removes only Pinky's recordings there, never your other files.

## 2026.1116.8 (2026-11-16)

- Agents with read-only access can now type into search boxes that don't say they are one, such as Pinduoduo's.
- When read-only stops an agent, the task card and the agent's message now say why: the agent's own access (change it in Settings › Agents), a read-only task it asked for, or Read-only mode (Settings › Safety).

## 2026.1116.7 (2026-11-16)

- Reading a long list on an iPhone, such as the Settings home page, no longer stops after the first screen as if the screens did not follow on. When a read does stop there, the agent is told which lines made it stop.

## 2026.1116.6 (2026-11-16)

- Screenshots and Checkup's "Seeing the screen" now work over USB on foldables and other phones with two screens, such as the vivo X Fold 6, and show the screen in use.

## 2026.1116.5 (2026-11-16)

- When the phone is unlocked outside Pinky, for example by a script, the agent's next action now goes ahead right away instead of being refused as locked for several seconds.

## 2026.1116.4 (2026-11-16)

- On iPhones below iOS 27, pressing Home on a locked phone now just wakes its screen. It used to report an error.

## 2026.1116.3 (2026-11-16)

- On iPhones below iOS 27, agents can now press the arrow keys (and Page Up / Page Down), for example to move the caret in a text field or turn pictures in Photos. They used to be reported as not supported.

## 2026.1116.2 (2026-11-16)

- On an iPhone, a swipe now scrolls by about its length instead of flinging past whole screens, so agents no longer skip rows.
- Agents can now read a long list on iPhone screens that don't mark it as a list, such as the main page of Settings.
- Agents can now name iPhone system apps such as Settings, Photos and Clock in English on a phone set to another language.

## 2026.1116.1 (2026-11-16)

- In a narrow Tasks panel, the task limit beside the buttons no longer shrinks to one letter a line: the buttons move below it when there isn't room.
- An Android phone on its cable that is also paired over Wireless debugging no longer shows up a second time as an offline phone with an address for a name.

## 2026.1115.11 (2026-11-15)

- When Pinky switches an iPhone to Pinky on the iPhone during a task, such as for a banking app that refuses screen sharing, the phone's page now says it is changing the connection and that the agent on your computer keeps doing the task. It used to read as if the task moved to the phone.

## 2026.1115.10 (2026-11-15)

- On Linux desktops that bind shortcuts for apps (KDE on Wayland), Pinky now shows the keys Stop all really has next to it, and none when the shortcut has no keys. The desktop now calls the shortcut "Stop all" instead of "Ctrl+Alt+.".

## 2026.1115.9 (2026-11-15)

- Tapping Send in a chat no longer asks as a payment just because the chat shows prices. It counts as a commit, so your rules for commits still apply.
- Sending a red packet (发红包, 塞钱进红包, 发送红包) now counts as a payment, so Pinky asks you first. Opening or claiming one you were sent asks nothing.

## 2026.1115.8 (2026-11-15)

- Quitting Pinky now keeps it closed: agents (and anything that starts `pinkyctl mcp` or `pinkyctl task` again, such as an MCP manager reconnecting) no longer start it in the background until you open Pinky yourself. They're told you quit it and pick up where they were once you open it.

## 2026.1115.7 (2026-11-15)

- "Only the apps I choose" now lists your phone's apps to tick, on a first-connection card and in Settings › Agents, in place of a field for typing their names. The apps the agent asked for are ticked already, and a name that matches no app on the phone is shown as such instead of being saved.

## 2026.1115.6 (2026-11-15)

- On Android, the pill that shows while a task runs or your computer uses the phone now shrinks to a small dot at the edge of the screen after a few seconds, so it no longer covers the app. Tap the dot to see the pill again, and drag it wherever you like.

## 2026.1115.5 (2026-11-15)

- The first time an agent connects to an iPhone after Pinky is installed or updated, it no longer waits about 30 seconds for text recognition to load: Pinky starts loading it as soon as the phone is connected. Thanks @Dshuishui.

## 2026.1115.4 (2026-11-15)

- Background displays now work on Samsung phones whose screen is off: Pinky misread how these phones report their screen's power, so a task with the phone locked ran on its own screen instead.

## 2026.1115.3 (2026-11-15)

- On Android, touching the phone while an agent's task is still opening its background display, or just after the phone reconnected, no longer pauses that task and the agent's next ones until you click Hand back.

## 2026.1115.2 (2026-11-15)

- Agents can now hand Ask Pinky a task (phone_task_run, pinkyctl task run) when its model comes from DeepSeek or another service with a key of its own, or from a server on your computer; before, Pinky said it had no API key.

## 2026.1115.1 (2026-11-15)

- An agent set to Only the apps I choose with no app listed can no longer use any app, as Settings › Agents says; before, it could use all of them. Settings no longer saves that choice without an app.

## 2026.1114.5 (2026-11-14)

- A phone can now have a window of its own: choose Open in a window in its ⋯ menu or right-click menu. The window shows only the phone's live screen and keys and works like the phone's page: a click takes over and Hand back gives it back. It keeps the screen's shape as you resize it and can stay on top of other windows.

## 2026.1114.4 (2026-11-14)

- Screen recordings of tasks now take several times less space: once a task ends, Pinky makes its recording smaller and every step stays readable. Settings › Privacy › Recording size is Smaller by default; choose Original to keep the phone's full picture. Recordings made before this release stay as they are.

## 2026.1114.3 (2026-11-14)

- You can now delete a single task from Activity: choose Delete in its More actions menu. Its steps, approvals, screenshots and screen recording are removed from this computer. A running task can be deleted once it ends.

## 2026.1114.2 (2026-11-14)

- Ask Pinky now works with OpenAI's GPT-6 models, such as GPT-6.1 Terra, which use tools only through OpenAI's Responses API. Other OpenAI-compatible services switch to it by themselves when a model needs it.
- Checking a model no longer says it answered without using a tool when the service refused the request: it shows what the service said and what to do.
- GPT-6.1 Terra and GPT-6.1 Sol join GPT-5.6 Terra in OpenAI's suggested models; GPT-5.6 Terra stays the default.

## 2026.1114.1 (2026-11-14)

- Typing on an iPhone connected through Pinky on the iPhone (WebDriverAgent) is now several times faster: a long sentence goes in about half a second instead of appearing one character at a time.

## 2026.1113.18 (2026-11-13)

- While an agent waits on a task it handed Pinky with phone_task_wait, each step now arrives with its own line and the same number as in the task's step list; before, a step could show the line of the step before it. Thanks @pseudoyu.

## 2026.1113.17 (2026-11-13)

- Buttons, menus and sidebar rows now show when you press them, and the update card no longer breaks the version across two lines.
- Pages, new requests and task steps now arrive with a short, calm fade or slide. With Reduce motion turned on in the system, they only fade.
- New icons throughout the app, and every row of a phone's menus now has one. An offline phone last connected by USB shows a cable.

## 2026.1113.16 (2026-11-13)

- You can let agents type passwords and one-time codes on emulators and Simulators, to test sign-ins with test accounts: Settings › Safety › Allow passwords on virtual phones (off by default). On real phones they never can. Thanks @ljh740.

## 2026.1113.15 (2026-11-13)

- Scripts can now hand Ask Pinky a task from a terminal with `pinkyctl task run "…"`, follow it with `status`, `steer`, `cancel` and `list`, and tell how it went from the exit status. Each script shows up as an agent of its own in Settings › Agents (name it with `-as`). Thanks @ljh740.

## 2026.1113.14 (2026-11-13)

- Android emulators that are gone for 10 minutes now leave Pinky's phone list instead of piling up offline, unless Pinky started them from Add phone or you gave them a setting of their own. Thanks @ljh740.

## 2026.1113.13 (2026-11-13)

- Pinky on the computer no longer holds on to step screenshots after you stop looking at them, so it uses less memory over a day of tasks. Thanks @ljh740.

## 2026.1113.12 (2026-11-13)

- Ask Pinky and Pinky on your phone can now remember things for later tasks. After a task it may suggest a note, such as a preference you told it or a quicker way through an app, and keeps it only if you choose Remember. See, edit or delete notes, or turn memory off, in Settings › Agents › Memory on the computer and Settings › Memory in the phone apps. Notes never hold passwords, codes, card, account, ID or phone numbers, or addresses, and each device keeps its own.
- Ask Pinky and Pinky on your phone now know their way around WeChat, Alipay, Meituan, Taobao, Xiaohongshu, Amap, Google Maps, Apple Maps, Clock, Calculator and Settings: they read a short guide when they open one of them.

## 2026.1113.11 (2026-11-13)

- Tasks for Pinky can now be scheduled: once, daily, on weekdays, weekly or every few hours, or only to tell you when a condition holds. Scheduled tasks run on the computer and on Android (not on iPhone); while nobody watches they never pay, ask for approvals by notification, and skip, with a note, when the phone is locked, in use or off.
- On Android, an optional floating button asks Pinky about what the screen shows: double-tap to type a question, touch and hold to speak it. Turn it on in Settings › This phone or from its Quick Settings tile.
- Share text, links and pictures from other Android apps to Pinky to start a task with them.
- Pinky's Quick Settings tiles on Android start a new task or turn the floating button on and off.
- Speak a task instead of typing it, in Pinky on Android and on the iPhone.
- On the iPhone, the New task in Pinky shortcut opens Pinky with a task, and text or a link from the share sheet, ready to start.
- Ask Pinky on the computer has an About the screen button that starts a task about what the phone shows now.

## 2026.1113.10 (2026-11-13)

- Agents can hand Pinky's own agent a whole task with the new phone_task_run, follow it with phone_task_wait, phone_task_status and phone_task_list, add to it or continue it with phone_task_steer, and cancel it with phone_task_cancel. The task works as that agent, within its access and your rules, and shows in Ask Pinky with the agent's name, where you can message or continue it too.
- Ask Pinky now has ready-made settings for DeepSeek, Qwen, Kimi, Zhipu GLM, SiliconFlow, Volcengine Ark, OpenRouter, Anthropic, OpenAI, Gemini, Ollama and LM Studio, each with its own key, model and address.
- Saving a key, model or address now checks the model right away and says clearly what went wrong.
- Settings shows how many tokens Pinky's own agent used today, in the last 7 days and in the last 30, by service and model, with the cost where the price is known; the task box shows today's. It stays on your device.
- Pinky on Android and iPhone offers the same services, the check and the usage.

## 2026.1113.9 (2026-11-13)

- While Pinky's own agent works on a task, you can send it a message from Ask Pinky on the computer or from the task screen on the phone, and edit or withdraw it until Pinky reads it.
- After a task ends, Continue lets Pinky carry on with the same task from a new message; its limits count anew.
- Pinky on Android can run its tasks on a hidden background screen and show them in a small floating window, so you keep using your phone meanwhile. Turn it on in Settings › Background screen (Android 13 and later, with Wireless debugging).

## 2026.1113.8 (2026-11-13)

- Pinky on Android now shows a task's steps, approval cards and the phone's status in the app's language (Chinese or Japanese) instead of English.

## 2026.1113.7 (2026-11-13)

- The iPhone mirror no longer looks too bright: whites no longer clip and dark parts are no longer crushed to black. Thanks @shrderek.
- Pinky on the iPhone now has its own icon on the home screen, in notifications and in the Live Activity, instead of a blank one.
- Pinky's logo now shows next to the title on the task screen of both phone apps.

## 2026.1113.6 (2026-11-13)

- On an iPhone with two screens, Home now says it may not have worked when neither the Home button nor the swipe up changed the screen, instead of reporting success.
- On an iPhone with two screens, taps that keep changing nothing are now reported as uncertain, even after an earlier tap worked.

## 2026.1113.5 (2026-11-13)

- Ask Pinky and Pinky on the phone now work with Gemini models through Google AI Studio's OpenAI-compatible API, which refused every step after the first.

## 2026.1113.4 (2026-11-13)

- phone_device no longer fails on Android 13 and later phones whose dark theme turns on at set times or at bedtime.

## 2026.1113.3 (2026-11-13)

- Scrolling a list from a button in it (such as Delete order in an order list) is now just a scroll: Pinky no longer asks you about it as a payment, or refuses it in read-only mode.
- Pressing Stop on Pinky's floating status on Android right after its accessibility service restarted no longer stalls and fails.

## 2026.1113.2 (2026-11-13)

- Ask Pinky and Pinky on the phone now work with OpenCode Go's OpenAI-compatible service, which refused every task asking for a session header.

## 2026.1113.1 (2026-11-13)

- Pinky on your Android phone can now do tasks by itself: type what you want in Pinky on the phone, with your own model key, and watch it work. Pinky on the phone is now one app.
- Both phone apps are now simply called Pinky.
- Pinky on the iPhone has a new look that matches Pinky on Android: setup, model and key, running a task, approvals and Activity.
- A task done on the phone now writes its summary in the language of the task.
- Starting a task on your Android phone no longer fails once after Android restarts Pinky's accessibility service.
- Pinky on your computer now tells you that Pinky on the phone can do tasks by itself and how to set it up, on the phone's card and in Settings › Phones.

## 2026.1112.16 (2026-11-12)

- Pinky Helper is now called Pinky for iPhone, and it speaks English, Simplified Chinese and Japanese.
- On iOS 27, you can pair Pinky for iPhone with your phone from the phone itself: pick Pinky in Settings › Privacy & Security › Developer Mode and type the code it shows. Not yet tried on a real phone.
- Installing from the computer now installs Pinky for iPhone and keeps its testing service running for you.
- Pinky for iPhone turns its VPN back on when iOS turns it off, and warns you two days before its signature runs out.
- A task no longer gives up when the first look at the phone's screen fails once.

## 2026.1112.15 (2026-11-12)

- A Wi-Fi Android phone now comes back after Pinky updates or restarts even while its screen is off: Pinky connects it again at the address it last used, instead of leaving it offline until you wake it. Some phones, such as those on HyperOS, stop announcing themselves on the network while asleep. Thanks to @vinsew for the report.

## 2026.1112.14 (2026-11-12)

- When an agent passes a `phone_read_list` continuation with the wrong direction or scroll area, Pinky still tells it what to pass, and now the corrected call reads on from where the list stopped instead of finding the continuation gone. Thanks to @pseudoyu.

## 2026.1112.13 (2026-11-12)

- On Android 15 and earlier without Pinky for Android, Pinky again refuses to type into an empty one-time-code field. Since 2026.1112.10 it could take the field's hint for text already typed and let the agent type there. Thanks to @pseudoyu.

## 2026.1112.12 (2026-11-12)

- New in Settings › Phones › Web mirror: **Answer approvals in the browser** lets you allow or deny a held step from your own phone through Tailscale. Each answer asks for Face ID, a fingerprint or the phone's passcode, and while an agent uses the phone the browser is on (and for 30 seconds after), the page there answers nothing. Payments, sends and agents' questions can be answered there; new agents, blocked apps and handoffs stay in Pinky's window. Off by default, and not yet tried with a real passkey in Safari or Chrome.

## 2026.1112.11 (2026-11-12)

- On macOS, the menu bar panel now has rounded corners, a translucent background and a shadow that follows its edge, like other menu bar apps. Thanks to @egoist for the report.

## 2026.1112.10 (2026-11-12)

- On iPhones and iOS Simulators, apps are now named as the home screen names them, in the phone's language (微信, not WeChat). Agents can still find them by their English names.
- Pinky no longer refuses to type into a field because of the text already in it. A message draft that mentions a "code", or Chrome's address bar showing an address with "code" in it, was taken for a one-time-code field.
- Typing into a "Barcode" field is no longer refused as a one-time code.
- Agents can read a long list in one call with `phone_read_list`: Pinky scrolls it, removes the overlap between screens and returns the text. Each scroll is a step in the task's history, and the read stops instead of asking you when a scroll needs your approval. Thanks to @lbyxunxunnini.
- When Pinky on an Android phone is running a task of its own, agents on the computer now see the phone as busy instead of failing, and Stop on the phone ends the computer's task.

## 2026.1112.9 (2026-11-12)

- Settings › Phones › Web mirror shows a phone's live screen in a web browser, on this computer or on your other devices through Tailscale. With "Let the browser use the phone" on, a second link also takes taps, swipes, Back and Home. Off by default. Thanks to @xcc3641.

## 2026.1112.8 (2026-11-12)

- On iPhones with two screens (iPhone Duo), Home goes back to the home screen with a swipe when the button does nothing, and when taps don't reach the screen in use, Pinky tells the agent so instead of reporting success.

## 2026.1112.7 (2026-11-12)

- An iPhone on iOS 27 left idle in Pinky for a minute and a half no longer keeps Pinky's connections to it open, so it stays smooth after an agent is done; Pinky reconnects by itself the next time it is needed.
- While nobody watches its screen, Pinky checks whether an idle iPhone on Wi-Fi is locked less often.

## 2026.1112.6 (2026-11-12)

- Each release now also carries Pinky for Android as its own download (pinky-android.apk), and one APK installs on every Android phone, 32-bit ones and x86_64 emulators included.
- The description of Pinky for Android's accessibility service now says that, on phones where you turn it on yourself, it stays on until you turn it off there.

## 2026.1112.5 (2026-11-12)

- On Android phones where only you can turn on Pinky for Android's accessibility service (such as vivo with OriginOS 6), Pinky now leaves it on after a task, after an update and after Pinky restarts, until you turn it off on the phone, so you no longer turn it on before every task. Settings › Phones and the checkup say that it stays on and that apps on the phone, banking apps among them, can see it.

## 2026.1112.4 (2026-11-12)

- While no agent has connected yet, Settings › Agents shows Connect an agent first, without scrolling.
- Choosing the team that signs the iPhone helper no longer runs off the window: a long team name is shortened in the middle, with the whole name on hover, and a long list of teams scrolls.
- The reminder above an iPhone that asks which team should sign the helper now has Cancel.
- When an update is available, What's new on its card gives the same day as What's new after the update; west of China it could show the day before.
- Approvals in English now ask for the action itself, as "Tap at 540,1200?" or "Press back?", instead of "Tapped at 540,1200?".
- When another program's adb server holds an Android phone on a USB cable, the checkup and Add phone › Android now say so, give its port, and explain how to free the phone for Pinky.

## 2026.1112.3 (2026-11-12)

- On phones that accept Pinky's change to their accessibility settings without keeping it, such as vivo phones with OriginOS 6, Pinky now says so right away: the Pinky for Android card, the checkup and Settings › Phones tell you to turn on Pinky in the phone's accessibility settings by hand, and tasks on those phones no longer wait 10 seconds for it first.

## 2026.1112.2 (2026-11-12)

- On a Mac that can sign the iPhone helper for more than one team, choosing a team in the reminder that the helper is about to stop working no longer pushes the phone off the window.
- That reminder now takes less room in a narrow window: its button moves under the words, and the phone stays larger.

## 2026.1112.1 (2026-11-12)

- Pinky Companion, Pinky's app for Android phones, is now called Pinky on the phone and Pinky for Android in Pinky. Phones update to it as before.
- On Xiaomi phones with MIUI or HyperOS, which ignore the taps, swipes, drags and back that Pinky sends while an agent works in the background, these now go through Pinky for Android instead. It asks Android for permission to perform gestures for this; where it can't, the agent works on the phone's own screen. Thanks @caozhangqing85-cyber and @demystify0137.
- Agents can no longer open Pinky's own app on an Android phone.

## 2026.1111.19 (2026-11-11)

- On macOS, Pinky's PIN and API key fields now keep what you type hidden from accessibility tools, as password fields should. Thanks @pseudoyu.
- On Windows set to English, Chinese text in Pinky now shows in one font, and numbers and English words wrap where they should.
- On Linux, text in Pinky's window is now laid out as in the desktop's other apps.
- On macOS, after an automatic update Pinky's window comes back when it was minimized to the Dock, as on Windows and Linux.

## 2026.1111.18 (2026-11-11)

- Ask Pinky now stops at its time limit even while the AI model is still answering, instead of finishing the task late. Thanks @pseudoyu.

## 2026.1111.17 (2026-11-11)

- Agents can now ask phone_logs for an app's log lines with kind "logs", as the tool describes it; it was refused before. Thanks @Talaxy009.

## 2026.1111.16 (2026-11-11)

- When the saved PIN doesn't unlock a phone, its card now offers Try again, which enters the PIN once more after Touch ID or Windows Hello, so you no longer have to pause and resume the phone to unlock it from the computer again. Pinky still never retries by itself. Thanks @demystify0137.

## 2026.1111.15 (2026-11-11)

- An iPhone that uses a private Wi-Fi address and that the Mac's device service lost on Wi-Fi now offers Restart device service…, instead of saying the iPhone is not on the same network. Thanks @poer2023.

## 2026.1111.14 (2026-11-11)

- Installing the iPhone helper and preparing iOS Simulators now work when Xcode is set to a custom build location (Xcode › Settings › Locations › Advanced…). Thanks @IOSTimor.

## 2026.1111.13 (2026-11-11)

- On a Mac with Xcode, Pinky can now install its helper on an older iPhone from its window (the phone's page, its checkup, and Add phone › Try an older iPhone), and install it again when its signature is about to run out, showing each step, asking you to unlock the phone when needed, and saying why when it fails.
- An iPhone on iOS 27 that Pinky can't show because an app on it is using the camera or microphone (during a call, for example) now says so on its page and in the sidebar, with what to do, and connects by itself once they're free.
- Agents can no longer uninstall or stop the Pinky helper on an iPhone, whatever its bundle ID.

## 2026.1111.12 (2026-11-11)

- You can now turn a phone's screen yourself: Rotate in the ⋯ menu under its picture offers portrait, landscape and the other ways it turns, with the current one marked. On an iPhone or iPad it needs the iPhone helper. Thanks @NaNhkNaN.
- On iOS 27, when the iPhone helper is installed, Pinky moves the phone to it by itself for what only the helper can do, such as turning the screen or a pinch, also an agent's, and goes back to the quicker connection afterwards.
- Pinching on the picture of an iPhone or iPad on iOS 27 now works when the iPhone helper is installed. The first pinch moves the phone to the helper; the next one goes through.

## 2026.1111.11 (2026-11-11)

- The iPhone helper (WebDriverAgent) now shows on the phone as Pinky Helper, with Pinky's icon.
- On a Mac with Xcode, `pinkyctl helper install` builds, signs and installs the iPhone helper in one command, also on a phone that is only on Wi-Fi. Run it again when the helper's signature runs out.

## 2026.1111.10 (2026-11-11)

- Pinky has a new, calmer look: a translucent sidebar on macOS and Windows 11, one set of sizes and spacing across every screen, and Settings in grouped rows.
- Activity shows a task's steps on a timeline, each with its picture.
- Add phone's choices, the dialogs, and the phone page's empty and error states are tidier and consistent.

## 2026.1111.9 (2026-11-11)

- Ask Pinky: type a task at the top of Tasks and Pinky does it on the phone by itself with an AI model you choose (an Anthropic- or OpenAI-compatible API, with your own key kept in the system keychain), under your rules and approvals and within step, time and cost limits.

## 2026.1111.8 (2026-11-11)

- When one agent app runs several conversations at once, as Claude Cowork does, one conversation can no longer take over or tap on a phone that another conversation is using.
- An agent that starts a new task on a phone still running its previous task is now told to end that task first, instead of Pinky ending it for the new one.

## 2026.1111.7 (2026-11-11)

- The panel that opens from a phone's battery now widens to fit its lines, so the battery and storage no longer break onto two lines in Chinese and Japanese.

## 2026.1111.6 (2026-11-11)

- A phone's page now shows its battery at the top right. Click it to see the phone's model, system version, battery and free storage. All phones shows each phone's battery too.
- Agents that read a phone's settings now also get its model, system, battery and storage.

## 2026.1111.5 (2026-11-11)

- Pinky no longer quits suddenly on Intel Macs while it shows a phone's screen. Thanks @chenjunpu.

## 2026.1111.4 (2026-11-11)

- A remote agent whose client opens a new session for every call no longer loses its task two minutes after its first call: the wait starts again each time a session closes. Thanks @pseudoyu.
- Stop all no longer shows before any phone is added.

## 2026.1111.3 (2026-11-11)

- Leaving Pinky on All phones no longer keeps an idle iPhone from locking: its tile shows the last picture until a task runs on it, so screen sharing stops and the phone locks by itself.

## 2026.1111.2 (2026-11-11)

- You can now pause Pinky's connection to a phone without removing it: Pause connection in the phone's menu stops its screen stream and keeps agents off it until you resume it or plug it in again, so the camera, microphone and banking apps work as usual.
- The phone page now shows when Pinky is streaming the phone's screen.

## 2026.1111.1 (2026-11-11)

- Agents in Claude Code now see the shape of a batch's steps and of the apps list, so they no longer have to guess it.
- Handing an iPhone on Wi-Fi to you to unlock no longer fails when the phone drops off the network for a moment as it unlocks.
- A locked iPad on Wi-Fi no longer fills the log with lines about it coming and going.

## 2026.1110.32 (2026-11-10)

- On Windows, the live picture of iPhones on iOS versions before 27 now works. Thanks to @kingmissh.

## 2026.1110.31 (2026-11-10)

- Pinky now makes sure the WebDriverAgent helper ends on the iPhone after a task, after a crash and when Pinky quits, so the phone locks on its own again.

## 2026.1110.30 (2026-11-10)

- Phone actions now answer within 45 seconds: a slow step comes back as uncertain for the agent to check, instead of the agent's app timing out and dropping the task.
- When a local agent's connection to Pinky restarts, its new connection carries on with the same task, keeping the apps you allowed.
- Reading an iPhone's screen through the WebDriverAgent helper over Wi-Fi is faster, and web pages inside apps are read once their content has loaded.
- When an iPhone app does not take pasted text (for example behind iOS's Allow Paste prompt), typing now reports that it failed and does not press Enter. Thanks to @stoicneko for the report.
- In read-only mode, agents can type in search boxes that apps draw themselves, such as Xianyu's.

## 2026.1110.29 (2026-11-10)

- Opening China Merchants Bank on an iPhone by its app id now moves the task to the WebDriverAgent helper, as opening it by name already did.
- When the iPhone asks for its passcode to allow the WebDriverAgent helper, Pinky now tells you to enter it on the phone and waits for it, instead of quietly staying on CoreDevice.
- Agents can no longer tap the keys of an app's own passcode keypad that is hidden from screenshots; they hand the phone to you instead, so a stray tap cannot use up a passcode attempt.
- An agent whose connection to Pinky was opened before Pinky updated is now told its tools changed, so new options are not silently ignored.

## 2026.1110.28 (2026-11-10)

- Scrolling the phone mirror with a mouse wheel now glides smoothly and flings like a swipe, instead of jumping a notch at a time. Thanks to @stoicneko for the report.

## 2026.1110.27 (2026-11-10)

- Removing one of two blocked apps with the same name (say Trust Bank on an iPhone and Trust Wallet on an Android phone) no longer makes Pinky quit, and unblocks only that app.
- Blocked apps now lists the apps of an iPhone on Wi-Fi once it comes online, so an app agents are kept out of no longer goes missing from the list.

## 2026.1110.26 (2026-11-10)

- Pinky started from Finder now reads Tailscale correctly on macOS, instead of failing with "The Tailscale GUI failed to start". Thanks to @lihongjie224.

## 2026.1110.25 (2026-11-10)

- The guide Pinky installs into your agents (SKILL.md) now updates with Pinky: each time Pinky starts, it replaces an older copy with the current one, so you no longer need to connect the agent again.

## 2026.1110.24 (2026-11-10)

- When Pinky Companion does not come on, the reason Pinky shows no longer includes the names of your other accessibility apps, so it is safe to paste into a public report.

## 2026.1110.23 (2026-11-10)

- On an iPhone, the on-screen keyboard now comes back after an agent types, for you and for apps that wait for it. When typed text went nowhere because no field had focus, the agent is told so and tries again instead of carrying on.
- Installing an app from the computer now offers Always allow. It covers one agent on one phone, for builds of the same app signed by the same developer, so your next builds go in without asking. Another app or another signer still asks, and uninstalling asks every time. Take it back in Settings › Safety.

## 2026.1110.22 (2026-11-10)

- On Linux, when Pinky started by an agent cannot open its window (no display, or missing libraries), Pinky now keeps running in the background as pinky daemon, so the agent stays connected. Thanks to pseudoyu.

## 2026.1110.21 (2026-11-10)

- Swipes, taps, drags and pinches on an element now stay clear of the on-screen keyboard instead of landing on its keys. When too little of the element shows above the keyboard, the agent is told to hide the keyboard first.
- An iPhone left on Automatic with the WebDriverAgent helper installed now switches a task to the helper by itself when the task opens DBS digibank or China Merchants Bank, so those apps run, and goes back to CoreDevice after the task. Agents can also ask for the helper with connection in phone_connect.

## 2026.1110.20 (2026-11-10)

- Quitting Pinky now also stops the adb it brought for Android phones, so no adb process is left running, unless another app such as Android Studio is using it. An adb you installed yourself keeps running. Turn this off in Settings › Advanced.

## 2026.1110.19 (2026-11-10)

- Unlocking a vivo phone from the computer now works when its lock screen asks for a fingerprint first: Pinky taps "Use password" and enters the PIN.
- Checking for and downloading updates now goes through GitHub's API when GitHub's download links fail, as they did for hours on 8 November.
- When Pinky Companion's service does not start on a phone, the message now also says what Android reported about the app's process, and Help › Send Feedback… includes it.
- On the very first run, an agent that connected the moment Pinky started could be refused with "bad agent token". It now connects.
- On iPhone, tapping a switch in Settings or a SwiftUI app now flips it instead of tapping its label, and the agent is told when a switch stayed as it was.

## 2026.1110.18 (2026-11-10)

- Dragging the timeline of a recorded task jumps straight to that moment and shows the right picture, also while paused, instead of replaying from the start. Thanks to tarou-jp.

## 2026.1110.17 (2026-11-10)

- On Windows, agents in the Claude and Codex desktop apps from the Microsoft Store now reach the Pinky you have open, instead of quietly starting a second one that Stop all could not reach. Thanks to stoicneko.
- On Windows, opening Pinky while an agent had already started it in the background no longer quits without a word: Pinky takes over, and the agent reconnects by itself. Thanks to stoicneko.

## 2026.1110.16 (2026-11-10)

- Approvals to change a phone's settings (rotation, appearance, location, language) and to read an app's logs now offer **More options › Always allow**, remembered for that agent and phone (and app, for logs) until you take it back in Settings › Safety. Thanks to vinsew.

## 2026.1110.15 (2026-11-10)

- When a phone is too slow to answer, agents are now told it timed out and what to do next, instead of that the call was cancelled. Thanks to NaNhkNaN.

## 2026.1110.14 (2026-11-10)

- On Linux, Pinky no longer leaves a new folder behind in your runtime folder each time it starts with phones over Wi-Fi on, and removes the ones earlier versions left. Thanks to pseudoyu.

## 2026.1110.13 (2026-11-10)

- On Windows, confirming with the password now works for an account without a password. When Windows still refuses to check it, Pinky says to set a password or a Windows Hello PIN.

## 2026.1110.12 (2026-11-10)

- An iPhone driven through the WebDriverAgent helper now reconnects by itself within seconds when the helper stops, instead of failing every action until Pinky is restarted. Thanks to NaNhkNaN.

## 2026.1110.11 (2026-11-10)

- On Windows, an iPhone that trusts this computer but still can't connect now says why, with a command to fix it that you can copy, and Pinky asks the iPhone to trust the computer again when the phone rejects its pairing record, instead of waiting for a tap that can't help. Thanks to kingmissh.

## 2026.1110.10 (2026-11-10)

- Agents can now tidy an Android home screen even when you have them work in the background: they can ask to use the phone's own screen for it, and you stay in control while you use the phone.
- Dragging an app on a Pixel home screen now lets go where the target went, although the launcher shrinks the page as soon as an app is picked up.
- While Pinky shows the phone, a drag, swipe or pinch that waits for you now draws its route on the phone's picture.
- When Pinky Companion is installed but its service does not come on, Pinky now says why, instead of saying the install did not finish. Thanks to pigracing.
- A phone that refuses installs over USB, such as a Xiaomi without a SIM card, now gets the Pinky Companion APK and steps to install it by hand, and Pinky no longer retries a refused update every few hours. Thanks to kunl.
- Agents on your tailnet, such as Grok Bot, can now reach a Pinky that serves remote agents through tailscale serve, instead of getting an error 403.

## 2026.1110.9 (2026-11-10)

- On a Mac, phones on Wi-Fi now come back by themselves after Pinky updates: Pinky restarts the adb server it started when that server lost Local Network access, and the checkup says what to do when another program's adb server can't reach your network. Thanks to NaNhkNaN.

## 2026.1110.8 (2026-11-10)

- Agents can now wait for whichever of several texts shows first, and only in one part of the screen, so they no longer keep pausing and looking again when they cannot tell what comes next. Thanks to chenzl25.

## 2026.1110.7 (2026-11-10)

- iPhones that Pinky drives through the WebDriverAgent helper now connect over Wi-Fi without a cable or Xcode, instead of failing with "WebDriverAgent did not start". Thanks to NaNhkNaN.

## 2026.1110.6 (2026-11-10)

- Pinky no longer refuses to type into a text field just because its hidden name contains a word like "footprint" or "barcode", which likely kept agents from typing into a note in Apple Notes on iOS 27. Thanks to KenWuqianghao.

## 2026.1110.5 (2026-11-10)

- Agents can now drag: move app icons to another home screen page or into a folder, reorder lists and move sliders, with the same approvals and rules as a swipe. Thanks to issenzhang.

## 2026.1110.4 (2026-11-10)

- Confirming it's you on Windows with an account that has no password now also works on the computers the previous fix missed, such as ones with long names: leave the password empty. Thanks to Kutius.
- On Windows, if your account is a Microsoft account you sign in to with a PIN or Windows Hello, Pinky now tells you to type your Microsoft account password when confirming it's you, instead of just failing.

## 2026.1110.3 (2026-11-10)

- On Linux, logging out and back in no longer lets a second Pinky start on the same history and phones while the first one is still running. Thanks to pseudoyu.

## 2026.1110.2 (2026-11-10)

- Confirming it's you on Windows now works when your Windows account has no password: leave the password empty and confirm. Thanks to Kutius.

## 2026.1110.1 (2026-11-10)

- On Linux, a Pinky started by a service or another program that leaves out `XDG_RUNTIME_DIR` now finds the Pinky already running on your desktop, instead of starting a second one whose approval requests never reach the window. Thanks to pseudoyu.

## 2026.1109.24 (2026-11-09)

- When a new agent waits for you to approve it, asking again now keeps waiting for your answer, instead of failing and starting a second approval.
- Force-quitting Pinky no longer leaves the iOS Simulator's WebDriverAgent build running in the background.
- With `PINKY_DEVICES` set, Pinky no longer queries or reconnects to the Android phones and emulators it leaves out.

## 2026.1109.23 (2026-11-09)

- Adding an iPhone on a Windows computer no longer fails with "certificate signed by unknown authority" when Windows has not downloaded Apple's root certificate.

## 2026.1109.22 (2026-11-09)

- `phone_observe` now tells agents that their app may show them a smaller copy of a screenshot, and that `save` keeps it at full resolution. Thanks to ferrraridave-coder.
- Stopping an app on an iPhone from a Windows computer now works.
- When an agent saves a task's report just as the screen recording starts, Pinky now still asks whether to give it the recording.

## 2026.1109.21 (2026-11-09)

- Agents can now turn the screen, switch between light and dark appearance, simulate a location and open an app in another language to test it. On a real phone you approve these first, and Pinky puts everything back when the task ends.

## 2026.1109.20 (2026-11-09)

- The live picture of a phone stops redrawing sooner once the phone's screen goes still, which saves power.

## 2026.1109.19 (2026-11-09)

- Agents can now install, update, uninstall and force-quit apps you build (an APK, or an `.ipa`/`.app` signed for your iPhone) from the phone's folder on the computer. Installing and uninstalling always ask you, with the app's name, version and signer, and **Allow for this task** covers an agent's next builds of the same app.
- Agents on another computer can now upload files for an iPhone, to install apps from.
- Agents can now read the log lines and crash reports of an app they are testing, to see why it failed. The first time in a task Pinky asks you (**Allow for this task** stops it asking again), except for development builds. Agents only get that app's own lines, and never the logs of banking, wallet, password-manager or blocked apps.
- A task's history shows how many log lines or crash reports an agent read, never what they said.
- Agents can now open links with `phone_launch` on Android (also on the background display) and iPhone: web pages, an app's own links (`myapp://…`), and call, message and email links. A link is judged as the app that opens it and as the tap it stands for, so blocked apps stay blocked and a payment link asks like a Pay button; the approval and Activity name the link and the app.
- Links that reach past the app they open in (`file:`, `content:`, `intent:`, `javascript:`, `data:`, Shortcuts) are never opened, under the new rule Unsafe links.
- Agents can pinch to zoom maps, photos and pages in and out, and turn them with two fingers (`phone_pinch`); iPhones need the WebDriverAgent helper for it.
- You can pinch on the phone's picture too: pinch on the trackpad, or drag with Option held (Alt on Windows and Linux) as in Xcode's Simulator.
- Agents can now save a screenshot as a file (`phone_observe` with `save`) and, as a task ends, its report as HTML and JSON (`phone_release` with `export`), for a bug report or a pull request. They go into the phone's folder on your computer and show only what the agent may see; agents on another computer get one-time download links.
- When an agent exports a recorded task, Pinky asks you whether it gets the screen recording too. Recordings show one-time codes and blocked apps' notifications, so they stay on your computer unless you allow it, each time; if you decline, the agent gets the report alone.
- Start an iOS Simulator or an Android emulator from **Add phone › Virtual phone** and use it as a phone, with the live picture, recordings, approvals and rules. Only you can start one.
- An emulator that quits while it starts now says why.
- Emulators Pinky starts have no sound, so they no longer crash while a Bluetooth headset switches to its microphone.
- An Android phone that is still starting up shows as starting, instead of getting a garbled name and no picture.
- On Android, Pinky can now type into text fields that refuse its usual way in, such as WeChat's chat box, including on the background display and with Chinese keyboards.
- On Android, when typed text does not reach the field, or the field ends up reading something else, the agent now gets an error instead of a silent "no change".
- Pinky now makes sure an Android phone it reaches over Wi-Fi is the phone you set up: another device on the network can no longer answer in its place. If you reset a phone yourself, its page offers to trust it again, or plug it in once.
- Android phones connected over Wireless debugging that Pinky hasn't used now wait for you to choose Use before Pinky touches them.
- iPhones with two screens, such as the iPhone Duo, now connect with the screen in use, unfolded or folded, and switch when you fold or unfold while connected.
- When an iPhone sends no live picture, the error now says which screen Pinky asked for, its checkup says what came instead, and Send feedback includes the details.
- Pinky now knows the iPhone 17e, iPhone 18 Pro Max, iPhone Duo and recent iPads by name.

## 2026.1109.18 (2026-11-09)

- In Settings › Agents, removing Pinky from an agent that changes its settings through its own command now shows an error when Pinky cannot read those settings, instead of saying Removed while the agent may still use Pinky. Thanks to tarou-jp.

## 2026.1109.17 (2026-11-09)

- On Linux, a Pinky unpacked from the `.tar.gz` now installs updates by itself: it checks the download, swaps in the new version's files, restarts into it, and goes back to the old version if the new one does not start. Other files in the same folder stay where they are. Thanks to pseudoyu.

## 2026.1109.16 (2026-11-09)

- On Linux and Windows, a paired iPhone or iPad on Wi-Fi now keeps its address while it answers there, so a forged network announcement can no longer pull Pinky's connection elsewhere; addresses no phone can have are ignored.
- On Windows, saving in Settings › Rules no longer fails when another program, such as a virus scanner, a backup or your editor, has the rules file open for a moment.

## 2026.1109.15 (2026-11-09)

- Pinky now checks that an iPhone or iPad it connects to is the one paired with this computer, by the certificate from pairing, so another device on the network can't stand in for it over Wi-Fi.

## 2026.1109.14 (2026-11-09)

- Agents can have a tap, swipe, typing, key press or app launch wait less for the screen to settle (`settle_ms`), so in games and videos, whose screens never stop moving, an action no longer waits 3 s for nothing. Actions you approve still wait the full time. Thanks to chenzl25.
- On an iPhone, Pinky now checks what typing put in the field: text that came out different, for example with a keyboard layout other than U.S., is reported instead of counting as typed. When typing key by key would enter the wrong letters, Pinky says why instead of typing them. Typing also no longer drops the first space after switching away from a Chinese keyboard, or waits twice for a phone clipboard that does not answer. Thanks to theniceboy.
- On Android, when an app opened on the background display does not show up there yet, Pinky now waits a few seconds and nudges the display. If the screen stays empty, it tells the agent so instead of returning an empty screen, and a screenshot then gives the right reason. Thanks to crown3.
- On Android 17, a task no longer moves to the phone's own screen when the background display cannot be read for a moment right after an app opens there.

## 2026.1109.13 (2026-11-09)

- An Android phone that hides its serial number from other apps is no longer listed once for each of its Wi-Fi connections, which could fill Phones and the menu bar with dozens of copies of the same phone. Pinky also no longer opens a second Wi-Fi connection to a phone that is already connected over Wi-Fi.

## 2026.1109.12 (2026-11-09)

- On Windows, an iPhone now keeps working over Wi-Fi when you unplug its cable, instead of going offline or staying "Locked on Wi-Fi" though it was unlocked. Thanks to yaoqiangyao.
- On Windows, Pinky no longer leaves an adb console window open when the adb on your PATH comes from scoop.

## 2026.1109.11 (2026-11-09)

- An Android phone's picture no longer stays on "Connecting…" when its video encoder stops after a still screen: Pinky restarts the video within a few seconds. Thanks to NaNhkNaN.

## 2026.1109.10 (2026-11-09)

- Agents can now find and open Android app clones (Dual apps, App Twin, Dual Messenger): each clone is listed as an app of its own, such as "WeChat (clone)", and opens on the phone's screen or in the background. A clone of a blocked app is blocked too.
- Pinky needs macOS 13 or later, as it did in practice already: the app, its Homebrew cask and the README now say so, instead of macOS 12.
- Choosing Use on an iPhone or iPad found on Wi-Fi no longer sometimes drops it for a moment and connects it a second time.
- An agent waiting for your approval now gets your answer even when you answer at the very moment its call stops waiting, instead of having to repeat the call.

## 2026.1109.9 (2026-11-09)

- The phone Pinky draws around a mirror now turns with the screen: an iPad or iPhone in landscape, or an iPad in portrait, gets an outline of that shape on its page, in All phones and in recordings, with corners that stay the same turned.

## 2026.1109.8 (2026-11-09)

- Android devices without an H.265 encoder, such as some TVs, now show a picture over Wi-Fi instead of "No picture: … read codec: EOF". Thanks to NaNhkNaN.

## 2026.1109.7 (2026-11-09)

- Pinky now speaks Japanese: choose 日本語 in Settings › Advanced › Language, or let it follow a computer set to Japanese. Thanks to tarou-jp for the translation.
- On Linux, iPhones and iPads work over Wi-Fi: unplugged, Pinky moves them to Wi-Fi instead of showing them offline. Nothing to install beyond `usbmuxd`. Thanks to pseudoyu.

## 2026.1109.6 (2026-11-09)

- When you unplug an iPhone or iPad that doesn't come back over Wi-Fi, Pinky now says so within about 10 seconds on a Mac: Lost on Wi-Fi when your Mac's device service lost it, or Not seen on Wi-Fi, with what may be hiding it, such as another network, a guest network, or a VPN.

## 2026.1109.5 (2026-11-09)

- An iPhone's or iPad's Checkup now has a Wi-Fi item: whether its Wi-Fi connection is on and whether Pinky turned it on, why not if it isn't, and whether this computer sees the phone on the network now. Feedback diagnostics include it too.
- On iPhones with iOS 27, a blocked app's notification banner over another app is now hidden from agents too, and covered in their screenshots.
- Settings › Privacy now says that screen recordings show a blocked app's notifications and its card in recent apps as they were; recordings stay on your computer.

## 2026.1109.4 (2026-11-09)

- iPhones and iPads now work in landscape: taps, swipes and what Pinky reads of the screen land in the right place whichever way the device is turned, and the mirror shows the screen the right way up.
- On iPads whose screen is mounted sideways, such as the iPad Pro, taps no longer land in the wrong place, in portrait too.
- Through the WebDriverAgent helper, alerts that show in landscape can now be tapped where they appear, an iPad held upside down shows the right way up, and Back on an iPad goes back instead of opening dictation.
- Recordings of an iPhone or iPad play back the right way up, also when the device was turned while recording.

## 2026.1109.3 (2026-11-09)

- A blocked app's notifications are now hidden from agents in the notification shade, on the lock screen and in banners, and its card in recent apps too: the agent reads only that something is hidden there, and its screenshots, and those in Activity, cover it with a gray box.
- Notifications of an app you blocked by its name are now hidden as well, not only those of apps blocked by their package.
- Settings › Safety › Add app now offers the apps on your phones to pick from, and warns when the name you type matches none of them.
- More Chinese banks' credit card apps are blocked by default, such as 买单吧, 发现精彩, 动卡空间, 浦大喜奔 and 全民生活, and Shanghai Pudong Development Bank's app is now recognized by its package.
- A disk image you put in Pinky's folder yourself now gets the same offer to download the third-party mirror's image when Apple won't sign it.

## 2026.1109.2 (2026-11-09)

- When Apple won't sign the developer disk image of Xcode on your Mac, Add phone now also offers to download the image from the third-party mirror, and Pinky then uses that image instead of the refused one, also after a restart.
- When a phone drops for a moment and comes back, an agent's request now waits until Pinky has reconnected it, instead of failing as offline.
- On a slow computer, pairing over Wi-Fi no longer ends with "The phone didn't answer in time" when the phone paired but Pinky couldn't find it on the network; it asks for the address Wireless debugging shows, as on other computers.

## 2026.1109.1 (2026-11-09)

- On iOS 27.2, "Unlock from this computer" works again instead of failing with "unknown backlight state".
- On Linux, iPhones no longer get stuck in "Needs setup" because Pinky didn't trust Apple's signing server. A certificate problem with that server now shows the actual error instead of asking you to check the internet connection.
- On Linux with KDE Wallet, "Unlock from this computer" now asks for the wallet's password instead of failing with "Can't lock object".

## 2026.1108.25 (2026-11-08)

- One-time codes are now hidden from agents everywhere on the phone's screen, not only in notifications: a code in a text message, an email or an iPhone banner reaches the agent as ••••••, and screenshots agents get, and those in Activity, cover it with a gray box. Screen recordings, which stay on your computer, are not covered.
- Agents connected over HTTP keep the phone from one call to the next, also when their client never sends back the session id (such as Grok Bot) or opens a new connection for every call. No proxy in front of Pinky is needed any more.
- All phones now scrolls when you have more phones than fit in the window, and a last row that isn't full lines up under the phones above instead of sitting in the middle.
- With many phones, the sidebar's list of phones scrolls too, so Add phone, Activity, Settings and Stop all stay within reach.

## 2026.1108.24 (2026-11-08)

- When a phone isn't on your tailnet, Settings › Phones now says whether Tailscale isn't connected on it or is signed in to another account, with Set up Tailscale to open the steps.
- Pinky now says that Android runs one VPN at a time: another VPN or proxy app on the phone turns Tailscale off.
- Feedback diagnostics now include Tailscale's state and the Android devices on your tailnet, without their names.
- When pairing over Wi-Fi fails, Pinky now says why: the phone ended the pairing, nothing at that address was waiting to pair, the phone didn't answer, or the computer's adb is too old. It no longer says the pairing code didn't match when you scanned a QR code.
- A QR pairing that fails now offers Pair with a code instead next to Try again.
- adb's own words for a failed pairing now go to Pinky's log, so feedback diagnostics include them.

## 2026.1108.23 (2026-11-08)

- When Apple won't sign the developer disk image Pinky has for an iPhone (the images of Xcode 26 and earlier no longer work for iOS 27), Add phone and the phone's Checkup now say which image it was and what to do: install or update Xcode from the App Store and open it once. Pinky no longer retries the same image, and tries again as soon as a newer one is there.
- On iPhones, apps are now found by the name their home screen shows: a task for 微信 opens WeChat, not 微信读书. A name that is only part of other apps' names no longer opens one of them; agents are told which apps it may mean.
- iPhones connected through the WebDriverAgent helper: a locked phone no longer reads as an app with an empty screen, and lists such as WeChat's chats no longer repeat each row's texts or show rows hidden under the navigation bar.
- Agents that reach Pinky over HTTP from another computer can now hand it a file for an Android phone: `phone_files` takes an upload, a small file right in the call or a file of up to 200 MB through a one-time link, and pushing it to the phone still asks you first.

## 2026.1108.22 (2026-11-08)

- Settings › Safety now describes Hide codes from agents as it works: one-time codes in notifications are masked before an agent reads them. It never blurred the screen itself.

## 2026.1108.21 (2026-11-08)

- On an iPhone with iOS 27, agents now see the elements of web pages in Safari (links, buttons and fields) rather than only the text read from the picture, and a web page's password field counts as one, so agents can't type into it.
- On an iPhone with iOS 27, agents can open http and https links with `phone_launch`: they open in Safari, and Pinky judges them by Safari's rules too, so blocking Safari or leaving it out of an agent's scope stops its links. The Installs and links rule still asks.
- Deleting old activity now stops if Pinky cannot finish reading which screenshots belonged to those tasks, instead of deleting the tasks and leaving the screenshots behind.

## 2026.1108.20 (2026-11-08)

- Plugging in an iPhone or iPad now turns on its Wi-Fi connection, as Finder's "Show this iPhone when on Wi-Fi" does, so it keeps working over Wi-Fi when you unplug it; you no longer need Finder or Xcode for that.
- Over Wi-Fi, screenshots of an iPhone or iPad for approvals, history and agents now come from the live picture, in a fraction of a second instead of up to half a minute.
- On iPhones, Pinky no longer takes a picture of a blocked app you haven't allowed, not even in memory.
- On Linux, `pinkyctl daemon` no longer says it keeps the computer awake when the system refuses a moment later; it reports the refusal and tries again in 5 minutes.

## 2026.1108.19 (2026-11-08)

- Android phones now read text that apps draw without describing it, as in mini-programs and other pages inside super-apps, games and maps: Pinky reads it from the screen on macOS and Windows, and agents can read and tap it. `phone_observe` takes `ocr: true` to read all the text on the screen.
- A blocked app you allow for a task is read this way too: agents get its text, never a picture of it.
- Taps on Android where the screen says little, such as a "Pay" button that is a picture, are now checked against the text drawn there.
- Pinky now reads text from screen pictures on Windows too.

## 2026.1108.18 (2026-11-08)

- Pinky in Chinese now shows What's new and the update notes in Chinese.

## 2026.1108.17 (2026-11-08)

- Typing on an iPhone no longer adds a space where you didn't type one, as when text is added after a word.

## 2026.1108.16 (2026-11-08)

- `pinkyctl daemon` now keeps the computer awake while an agent task runs and while a phone is connected through Tailscale, as the app does, so it no longer needs `caffeinate`.

## 2026.1108.15 (2026-11-08)

- Watching a phone takes about a third of the CPU it did: the video's frames go to the GPU as the phone sends them, without converting each one first. Recordings play the same way.
- Screenshots saved from a phone's screen are at the phone's full resolution.
- Windows and Linux computers stay awake while an agent task runs, and while a phone is connected through Tailscale with Keep this computer awake for phones away on, as Macs already did.

## 2026.1108.14 (2026-11-08)

- iPhones and iPads now work over Wi-Fi too, on by default: one you use with Pinky keeps working when you unplug it, while it's on the same Wi-Fi as your computer, and a running task moves between the cable and Wi-Fi by itself. Turn it off in Settings › Phones.
- When Pinky finds an iPhone or iPad on Wi-Fi that it hasn't used, such as a family member's iPad paired with your computer, it shows it as Found on Wi-Fi and leaves it alone until you choose Use or Ignore.
- A locked iPhone or iPad on Wi-Fi shows as Locked on Wi-Fi, and Pinky connects once you unlock it; it leaves a sleeping phone alone, also one without a passcode, so its screen doesn't light up. An agent that needs it asks you to unlock it.
- Over Wi-Fi, Pinky reads the text on an iPhone's screen from the live picture, which is much quicker than a screenshot there (about 5 seconds).
- When a Mac's device service loses an iPhone on Wi-Fi, which it can do for up to an hour after the phone's connection broke once, Pinky notices, shows it as Lost on Wi-Fi and offers to restart the service: macOS asks for an administrator's password, and every iPhone and iPad disconnects for a second or two. To notice it, Pinky looks for your iPhones on the local network, so macOS may ask whether Pinky may do that.
- Add phone › iPhone says which steps need the cable: trusting the computer, and making the Developer Mode switch appear; the rest works over Wi-Fi.
- A phone Pinky is connecting to, or moving between the cable and Wi-Fi, shows as Connecting or Moving to Wi-Fi rather than offline.
- iPads are called iPads, with their model names.
- Use your Android phone when it's away from your computer's network, as when you're out and the computer is at home, through Tailscale: turn on Use away from home for the phone in Settings › Phones once while it's near the computer, and Pinky keeps reaching it wherever it is. Add phone › Android has the steps, with buttons to get or open Tailscale and to connect the phones on your tailnet.
- Pinky says what Use away from home opens before turning it on (the phone's adb listens on the network until it restarts) and turns it off with one click, or when you remove the phone.
- New in Settings › Phones: Keep this computer awake for phones away, on by default, so agents can still reach a phone connected through Tailscale.
- Through Tailscale, Pinky streams the phone's screen lighter (1 Mbit/s, 15 frames a second), since the phone's upload carries it.
- Android 10 phones, which have no Wireless debugging, can now leave the cable too: plug the phone in and choose Use Wi-Fi instead… in the ⋯ menu under its picture. Pinky reconnects it by itself when it comes back to the network, and after the phone restarts its page says to plug it in once and choose Use Wi-Fi again; Stop the Wi-Fi connection turns it off.

## 2026.1108.13 (2026-11-08)

- On Windows, a task's screen recording no longer takes in a moment of your own use of the phone from just before the task started or just after it ended.
- An iPhone below iOS 27 set to connect through CoreDevice now says in your language that it needs another connection, with a button to Settings › Phones.

## 2026.1108.12 (2026-11-08)

- An agent that connects to a phone waiting for a step (trusting the computer, allowing USB debugging, Developer Mode) now hears which step, instead of being told the phone is offline, and can ask you for it. Pinky's request card then says the agent goes on by itself once the phone is ready.
- An iPhone waiting for its passcode before the WebDriverAgent helper may control it now says so in your language.
- A phone that never connected fully and was unplugged leaves the phone list after two minutes, such as the extra entry Windows showed for a phone before its USB driver was installed.
- `pinkyctl devices` no longer prints an offline phone's reason twice, and lists phones that need setup as such.
- On phones that ask before installing apps over USB, the Update card for Pinky Companion now says why to update when it is signed with the old public key: anyone could make a fake update of it, and the new version is signed with Pinky's private key.

## 2026.1108.11 (2026-11-08)

- Pinky Companion's accessibility service is now on only while an agent works on the phone: it turns on as a task starts and off a few seconds after the task ends or you take over. Banking apps that refuse to run next to an accessibility service from outside an app store work again the rest of the time.
- Pinky Companion is now signed with Pinky's private key. Builds signed with the old key, which was public, are removed and installed again by themselves when the phone is free, and Pinky tells you; phones that ask before installing over USB wait for you to tap Update.
- The FAQ says which apps can notice Pinky Companion and what to do about it.

## 2026.1108.10 (2026-11-08)

- Pinky now knows when the WebDriverAgent helper on an iPhone stops working: with a free Apple ID its signature lasts 7 days. Two days before, the phone's page and its checkup remind you to install it again from Xcode, with how to do it.
- Once the helper's signature has run out, the iPhone shows as needing setup and says why, instead of failing to start the helper.
- An iPhone set to connect through the helper without it installed now says so in your language, with how to install it.
- Phones waiting for a step before Pinky can use them (allowing USB debugging, trusting the computer, Developer Mode, the developer disk image, a USB driver) now show as needing setup instead of offline, and their page says what to do in your language.
- A phone unplugged while it waited for a step now shows as offline instead of still asking for that step.

## 2026.1108.9 (2026-11-08)

- Pinky now mounts Apple's developer disk image on iPhones with iOS 27 by itself, in a second or two. This corrects 2026.1108.8: Xcode is no longer needed to mount it once.
- Fixed iPhone connections that could treat Pinky as an old host, which broke large transfers on that connection.
- The "You're in control" bar now sits above the phone in Pinky's window instead of over the top of its screen, so buttons there, such as an app's back button or menu, can be clicked from the computer.
- Clicking the phone in Pinky's window to take over now always finishes that tap on the phone (it could stay held down), and what you type right after reaches the phone.
- On a locked phone, the dimming and the "is locked" label step aside while the pointer is on the phone in Pinky's window, so you can unlock it there by hand.

## 2026.1108.8 (2026-11-08)

- A correction to the last release: on iOS 27, Pinky can't yet mount Apple's developer disk image by itself (it waits until it times out). Open Xcode once with the iPhone plugged in; the iPhone keeps the image when it restarts.
- Pinky now notices within a minute when an iPhone's developer disk image goes away while it stays plugged in, and checks again whenever an iPhone is plugged in or restarts, instead of still showing it as connected.
- Add phone › iPhone shows an iPhone that is already connected and ready, instead of looking for one.
- Pinky's log now records each step of preparing an iPhone: mounting the developer disk image (how, how long, and why it failed), the Developer Mode switch, the trust request and the image download.
- When something in Pinky gets in an agent's way, the agent now tells you afterwards and suggests reporting it with Help › Send Feedback…, leaving out what was on your screen. It never posts a report without your yes. Update in Settings › Agents gives your agents the new guide.
- On iPhones below iOS 27, Pinky now notices when the developer disk image is not mounted, instead of failing later when it starts the WebDriverAgent helper.

## 2026.1108.7 (2026-11-08)

- iPhones no longer need Xcode's Devices window: Pinky turns on what the iPhone needs for development by itself, and again after every restart. Add phone › iPhone walks you through the steps (trusting the computer, Developer Mode) and says what to do when one is stuck.
- Pinky uses Xcode's developer disk image when Xcode is installed. Without Xcode, Add phone can download the image, when you click Download, from github.com/doronz88/DeveloperDiskImage, a third-party copy of Apple's files, and checks every file against pinned checksums.
- Each iPhone's checkup now covers trusting the computer, Developer Mode and the developer disk image.
- On Linux, iPhones plugged in after Pinky started are found; before, Pinky had to be restarted. Add phone says when Windows lacks Apple's iPhone driver or Linux lacks usbmuxd.

## 2026.1108.6 (2026-11-08)

- You can now remove a phone from Pinky: Remove this phone… in the phone's ⋯ menu, on its page while it is offline, on its tile in All phones, by right-clicking it in the sidebar, or in Settings › Phones. Its saved PIN and settings go; its history stays unless you choose to delete it too.
- A phone you removed over Wi-Fi stays away until you pair it again or plug it in, even when adb reconnects it by itself. Pinky doesn't unpair the phone from your computer, so other apps that use it keep working.

## 2026.1108.5 (2026-11-08)

- Pinky now carries its own adb on macOS, Windows and Linux, so Android phones work without installing Android's platform tools. It still uses the adb you already run, such as Android Studio's or Homebrew's, also when Pinky is opened from the Finder.
- On Windows, Add phone shows Android phones that lack a USB driver and how to get one; on Linux, it shows the steps that let Pinky reach the phone over USB.
- Add phone › Android walks you through connecting your phone step by step for its brand, such as Xiaomi, OPPO, vivo, HONOR, HUAWEI, Samsung and Pixel, including each brand's extra switches.
- Each phone has a checkup that lists what works and how to fix what doesn't, such as Xiaomi's USB debugging (Security settings) or a phone that needs a restart. When adb itself is the problem, Pinky says so first.
- Pinky finds the agents on your computer, such as Claude Code, Claude Desktop, Codex and Cursor, and connects them with one click, the Pinky skill included. Until one is connected, Pinky offers to do it.
- Each release includes Pinky's MCP bundle for Claude Desktop, which adds Pinky with a double-click.

## 2026.1108.4 (2026-11-08)

- You can now choose how Pinky connects to each iPhone in Settings › Phones: Automatic, CoreDevice (nothing to install, iOS 27 and later) or the WebDriverAgent helper. Through the helper the iPhone shares no screen, so banking apps that refuse screen sharing (DBS digibank and China Merchants Bank in testing) keep working while Pinky is connected.
- Unlocking an iPhone from the computer also works through the WebDriverAgent helper.
- When an iPhone asks for its passcode before the WebDriverAgent helper can start, Pinky says so in Settings and connects once you enter it, instead of starting the helper over and over.

## 2026.1108.3 (2026-11-08)

- On iPhone, alerts and notification banners now reach the agent, and Pinky's code masking and hiding of blocked apps' notifications apply to them.
- On iPhone, Pinky stops the live picture after 30 seconds when nobody is watching, so banking apps that refuse to run while the screen is shared, and the camera and microphone, work for you again.
- On iPhone, the app in front is always named by its bundle id, also right after a session starts and while Face ID is on screen, so blocked apps stay blocked.
- On iPhone, elements keep their numbers between reads, picker wheels read as their values, and rows hidden behind the tab bar are left out.
- On iPhone, the agent is told when part of the screen, such as some apps' passcode keys, is hidden from screenshots and the mirror.
- Unlocking an iPhone from the computer swipes again when notifications cover the lock screen.

## 2026.1108.2 (2026-11-08)

- By default, Pinky now asks only before payments (Settings › Safety › When should agents ask you?). Installs that never changed this setting move to it too; if you changed any safety setting, your choice stays.
- Buttons that move money, such as Sell, Swap, Trade, Repay, Borrow, Stake, Withdraw, Transfer, 买入, 卖出 and 还款, now count as payments and ask, with or without an amount on the screen.
- "Bin" and "Remove" buttons now count as deletions, as "Delete" and "Trash" do.
- More banking, payment and crypto apps are blocked by default, among them DBS, OCBC, UOB, Trust Bank, OKX, Coinbase, Crypto.com and ether.fi; Singpass is blocked with the password managers.
- An app blocked as part of a family of apps, such as all of one bank's apps, can now be unblocked on its own in Settings › Safety.
- Edits to the rules files take effect while Pinky runs, and Settings › Safety shows them.
- Opening a blocked banking or wallet app now asks you instead of failing. If you allow it, the agent may open and read it for the rest of that task; what your rules ask about there still asks, and Pinky keeps no screenshots or recordings of it.
- An agent can start a task read-only, and a new agent that asks for read-only gets that choice first. The scope menu says plainly what each choice allows.

## 2026.1108.1 (2026-11-08)

- Approvals now show the whole phone screen with what the agent wants to tap marked, next to a close-up you can read, so you can tell the app, the page and the button at a glance. Swipes show as an arrow.
- Click an approval's screenshot to see it larger.
- Approval cards in the main window show the screenshot when that phone isn't the one on screen.
- When an approval has no screenshot, it says why, such as the phone being locked or the app being blocked.
- Taps on buttons whose words only show in the picture, such as in web pages inside apps, are now checked against your rules too.
- Waiting for text matches whole words, so waiting for "Stop" no longer stops at "Stopwatch".
- After Home or opening an app, the agent's next step waits until the app in front has changed.
- Unlocking a phone from the computer no longer ends a handoff that asked you for more than the unlock.
- A tap on a dimmed backdrop, such as the area around a menu, lands where nothing lies on it instead of on what is underneath.
- Agents keep their Pinky connection when Pinky quits and pick up again when it reopens.
- The Windows and Linux packages now carry FFmpeg, so the live mirror works there without installing it.
- The command that Homebrew and the Linux packages install is now `pinkyctl`, because `pinky` is also a coreutils command: it took Pinky's place on many Macs and kept the `.deb` from installing on Debian and Ubuntu. Agents set up with `pinky mcp` need `pinkyctl mcp`, or the command in Settings › Agents.
- Settings › Agents shows ready-to-copy commands that add Pinky to Claude Code and other agents.

## 2026.1107.9 (2026-11-07)

- Unlocking an iPhone from the computer works again after the phone locked during a long session.
- Typing Chinese or other non-English text on an iPhone no longer fails the first time after a quiet spell.

## 2026.1107.8 (2026-11-07)

- On iPhones below iOS 27 without the WebDriverAgent helper, Pinky now says up front that taps, swipes and typing need the helper; it can still show and read the screen and open apps.

## 2026.1107.7 (2026-11-07)

- Pairing a phone over Wi-Fi no longer hangs on "Pairing…" when Android's adb tools have stopped seeing the network, as they do after the computer's network changes (for example when an iPhone is plugged in): Pinky now finds the phone itself.
- Phones paired over Wi-Fi come back by themselves when they return to the network, even when adb no longer sees it.
- When pairing over Wi-Fi takes long, Add phone says what is likely wrong, such as the phone not showing up on the network or, on a Mac, Pinky not allowed to use the local network, and offers to pair with a code instead.
- Pairing with a code now also works on networks where Pinky can't find the phone: it asks for the address Wireless debugging shows and connects there.
- On a Mac, Pinky asks for Local Network access to find Android phones over Wi-Fi, and says why.

## 2026.1107.6 (2026-11-07)

- The mirror no longer stays on "Connecting…" when you come back to a phone after a while.
- Unblocking an app in Settings › Safety now works for apps that are blocked by their id, such as Wise.
- An agent's tap on an element keeps working when the iPhone reports that element under another parent or role.
- Waiting for text now also finds text that only shows in the picture, such as in web pages inside apps.
- When a task lists app names that match no installed app, the agent is told which ones.

## 2026.1107.5 (2026-11-07)

- On Windows, Pinky now installs updates by itself, as on macOS: when you're not using it, or when you click Update now, it runs the new installer quietly, starts the new version and shows what's new, and goes back to the version you had if the new one doesn't start. Agents connected through `pinky mcp` stay connected.
- On macOS, Pinky installs an update only after checking that Apple notarized it.
- When an update fails, Settings › Advanced says why, for example that the new version didn't start.
- Homebrew no longer prints a deprecation warning about Pinky's cask with every `brew` command.
- When an agent asks you a question, the answer no longer offers "Allow for this task", which granted nothing there.
- Activity marks the steps that ran without asking because of an Always allow.

## 2026.1107.4 (2026-11-07)

- iPhones on iOS 17.4 to 26 can now be connected. With the WebDriverAgent helper, installed once from Xcode, agents can do everything they do on iOS 27; this is tried on the iOS 18 and 26 Simulators, not yet on such a phone.
- Without the helper, Pinky shows and reads an older iPhone's screen and opens apps; it cannot swipe or type there.
- Pinky says why it cannot drive an iPhone on iOS 17.3 or earlier.

## 2026.1107.3 (2026-11-07)

- Turning Record the screen, Keep activity, Read-only mode or usage statistics on and off quickly no longer leaves Pinky with an earlier choice than the switch shows.

## 2026.1107.2 (2026-11-07)

- "Always allow" on an approval now lasts: in that app, Pinky stops asking about steps like that one, in later tasks and after a restart. Settings › Safety › Always allowed lists them, and any of them can be made to ask again. It never lifts a block, read-only mode or what an agent may do, and "Ask before every action" still asks about everything.
- "Always allow" is offered only where Pinky can keep it: not for an agent's own questions, copying files, or opening apps and links.
- Settings › Safety has a rules editor: add, change, reorder and remove your own rules (apps, categories, actions, button text; Ask, Block or Allow), with Pinky's built-in rules shown alongside. Removing or loosening a rule that blocks asks you first.
- Buttons that show only an icon, such as a paper plane that sends or a trash can that deletes, now ask before they commit, like buttons with words.

## 2026.1107.1 (2026-11-07)

- The first release of Pinky: AI agents such as Claude Code, Codex and Cursor operate your iPhone or Android phone over MCP while you watch on your computer, approve risky steps, take over and look back at what happened.
- Android phones over USB or Wi-Fi. The companion app, which Pinky offers to install, reads the screen in about 70 ms and types any language; on Android 13 and later agents work on a background display while the phone stays locked.
- iPhones on iOS 27 or later over USB, with nothing to install on the phone.
- Unlock a locked phone from the computer with Touch ID (Windows Hello on Windows); agents never see the PIN.
- History of every task, with recordings and export.
- Pinky for macOS 12 or later (Apple silicon and Intel), Windows and Linux; on macOS, `brew install --cask diygod/tap/pinky` also installs the `pinky` command.
- Pinky keeps itself up to date: it tells you when a new version is out and what changed, installs it by itself when you're not using it (Settings › Advanced › Update automatically), and shows what's new afterwards.
- Pinky Companion on your Android phones is updated by itself while the phone is free, and its service stays on.
- Pinky shares anonymous usage statistics and crash reports to help find what to fix: counts such as tasks run and tools used, never your screens, what you type, app names, phone names or PINs. Turn it off in Settings › Privacy or with `DO_NOT_TRACK=1`; Settings › Privacy › What's shared shows exactly what goes out.
- Help › Send Feedback… opens an issue on GitHub with your message (and diagnostics, if you choose to attach them) filled in; you review it there and submit it yourself.
- Pinky speaks Simplified Chinese. It follows your Mac's language, and Settings › Advanced › Language switches between System, English and Simplified Chinese right away, without a restart.
- In Chinese, agents' steps, approval requests, phone status lines and update messages read in Chinese too. What agents and apps write stays as written.
