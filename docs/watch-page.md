---
title: The watch page
description: "Show the field's cameras and the score on a screen in another room, over the school's network, without letting that network into the field."
---

# The watch page

People in another room, such as the workshop, can watch the field: the cameras live, with the FMS's audience display on top. It works
over the network that your field's router is plugged into, such as the school's. This page is for whoever looks after the field.

> [!NOTE]
> **Tried in simulation only**, with simulated cameras and a real FMS on one computer. A real router, a school's network and a TV have
> not been tried. Tell us how it went: <https://github.com/Galaxia5987/galaxia-fms/issues>.

![The watch page with three simulated cameras and the score of a test match over them](images/watch-page/watch.jpg)

They can only watch. No recordings are there, and nothing of the FMS, the field or the robot can be changed from it. When the FMS is
off, as on a programming evening, the cameras are there alone.

> [!IMPORTANT]
> Everybody in front of a camera is on that screen, all the time and not only in a match. Tell them, and ask whoever decides about it
> at your school first ([people in the pictures](people/privacy.md)).

## Turn it on

You need the camera program on the driver station computer ([cameras](cameras/overview.md)), and the field's router in router mode
([internet](network/internet.md)).

1. **Driver station computer:** in Galaxia Driver Station press **Watch page**, at the top right. In a browser it is
    <http://localhost:8791/visitors>. Press **Turn the
    watch page on**. Windows asks for an administrator: that lets other networks reach this one port.
2. Tick **The cameras**, and untick those that nobody should see. A camera that you add later stays off until you tick it.
3. **The router:** open its page. On a TP-Link Archer go to **Advanced**, **NAT Forwarding**, **Port Forwarding** and press **Add**: external
    port 8800, internal port 8800, protocol TCP, and the driver station computer as the device (`10.0.100.20`). Let no other port
    through, and do not use **DMZ**, which lets all of them through.
4. On the router's **Network Map** read its **Internet** IP address, and write it on the watch page's settings. You get the link.
5. **In the other room:** open that link. The screen keeps the code for half a year. Press **Full screen**, and **Sound on** if you want to
    hear the match.

![The settings of the watch page, with made-up values](images/watch-page/settings.jpg)

> [!IMPORTANT]
> **In FMS mode nobody gets in**, on a field whose switch separates the teams. The router leads to `10.0.100.20`, and the driver station computer is on its team's
> network then. The page works again in normal mode. To have it during matches with the FMS,
> [a computer of its own](network/index.md#a-computer-of-its-own) collects the cameras.

## Who can watch

Whoever has the code, or the link, which has the code in it. **Make a new code** sends everybody back to the start. You can also let in
anybody on the other network without a code: at a school that is everybody there.

The pictures go over the other network without encryption, as the page has no certificate. Somebody who can listen in on that network
could see them.

## Turn it off

Untick **The cameras**, and within seconds only the score is left. **Turn the watch page off** ends all of it. Both stay so after a restart.

## Good to know

- **A camera with something to blur is never there.** Live video cannot be blurred before it leaves. One whose faces you let on the
  livestream without blur is there if you tick it.
- **Ten videos go out at once**, three screens with three cameras each, so that the robot keeps its share of the cable. Whoever comes
  after that gets a picture a second instead. iPhones get pictures too.
- Click a camera to see it alone, and again to go back.

## When it does not open

| What you see | What to do |
|---|---|
| It opens on the driver station computer with `http://localhost:8800`, but not in the other room | Look at the router's **Internet** address again: the school can give it another one. Ask the school's IT to keep it the same |
| **This computer is not on the field's network now** in the settings | The field is in FMS mode, see above. In normal mode: press **Put 10.0.100.20/24 back** in Galaxia Driver Station |
| The address is right and nothing comes | The school's network may keep its devices apart, or its Wi-Fi from its cables. Try from a computer that is plugged into a socket near the field's, then ask IT whether the workshop may reach the router's address on TCP port 8800 |
| **Windows' firewall still keeps others out** in the settings | Press **Let them in** and say Yes to Windows |
| Cameras, but no score | The FMS does not run, or the driver station computer does not reach it |
| Galaxia Driver Station says that the camera program does not run, or is too old | Run the newest `galaxia-cameras-setup.exe` on the driver station computer |
| **Too many wrong codes** | Wait ten minutes |
