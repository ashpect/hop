# The app canvas, as files

A copy of the Main page of the canvas "hop · the app" (https://claude.ai/artifact/JPBQWWHPnQssSsbvXT6dwg), taken on 2026-12-28. One file per screen. Each file is the screen's markup with its styles inline, and a small script at the end that holds the sample data.

| File | Screen |
|---|---|
| Main.dc.html, OnbFolder.dc.html, OnbAgent.dc.html, OnbReady.dc.html | Onboarding, steps 1 to 4 |
| OnbSix.dc.html | "hop in six lines", the card over the first Home, shown once |
| OnbHome.dc.html, OnbHomeHops.dc.html | The first Home, and Home once hops come |
| ShareLearn.dc.html, HopLearn.dc.html, CustomLearn.dc.html | The three learn pages |
| IconMenu.dc.html | The menu behind the owner's icon |
| Settings.dc.html, SettingsFolder.dc.html | Settings, and moving the hop folder |
| Home.dc.html, HomeQuiet.dc.html | Home, with what waits on you in two tabs, and with nothing waiting |
| Notif.dc.html, NotifJoin.dc.html | The notification in the menu bar |
| Resources.dc.html | Resources, the list |
| AddResources.dc.html | Add resources: the cards to pick from. The whole flow can be clicked through from here |
| AddSuggested.dc.html | An app hop does not know, with actions Claude Code suggested |
| AddText.dc.html, AddWaiting.dc.html, AddProposed.dc.html | Custom: the text for Claude Code, waiting for it, and the card it proposed |
| AddChange.dc.html | A card opened, and "Change" |
| CustomAdd.dc.html | Not on the Main page any more: the pop-up to add a custom resource, as the app had it until Add resources was built |
| File.dc.html | A file opened |
| Action.dc.html, ResourceCalendar.dc.html | A custom resource opened |
| People.dc.html, Person.dc.html | People, and a person opened |
| Rules.dc.html, RulesTalking.dc.html, RulesAll.dc.html | Rules, in its three states |
| Activity.dc.html, ActivityExchange.dc.html | Activity, and one exchange opened |
| Devices.dc.html, Device.dc.html, DevicesJoin.dc.html | Devices, with the web agents under them; a device opened; a device waiting to join |
| DeviceAdd.dc.html, DeviceAddWindows.dc.html, DeviceAddPhone.dc.html | Add a device or an agent: macOS, Windows, phone |
| DeviceAddWaiting.dc.html, DeviceAddConnected.dc.html, DeviceAddTwo.dc.html | The same page once the prompt is copied, with one web agent connected, and with two |
| ConnectText.dc.html | What a web agent reads, `/connect.txt` |
| AllowAgent.dc.html | The page you press Allow on when a web agent connects |

The words and rules behind the screens are in `hop-design.md`. Where a screen and the notes 00 to 06 disagree, the notes win. Four known places: the screens where a device waits to join (decision 40 says signing in is enough), Undo, "It passes by you first" on the Ask switch (decision 39), and Add resources (`hop-design.md`, section 11, item 10).
