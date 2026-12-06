<!-- SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel> -->
<!-- SPDX-License-Identifier: MIT -->

# Frequently Asked Questions

### Has anyone every actually asked anything about this product?
No. This FAQ is purely hypothetical.

### Can you help me convert my portrait to a depth map?
If you're computer savvy and have a gaming PC: yes, see [this page](input_images.md)
Otherwise, unfortunately no. You can try loading the portrait directly into the tool, but it likely won't look good.

### Do you plan to continue developing this tool?
To some extent, yes. I plan to add some simple image editing options to pre-process the input before converting it to STL (e.g. 1:1 cropping area selection, white/black levels, *probably* with histogram). Anything to make my life a little bit easier when I promise to make an engraved coin for someone. But it won't compete with the extensive editing tools in commercial relief editing applications, and it won't feature the actual photo-to-depth-map logic.

### Is this tool being actively supported?
'Actively' is probably not the right word, as it's pretty much good enough for my purposes already. However, feel free to submit issues, I guess GitHub will e-mail me about them and I may check them out in the weekend if I don't have any other plans.

### Do you have some tips not mentioned elsewhere?
Yes: when creating a (human) portret relief, never use a frontal face. It is very difficult to get the eyes looking correct, I got the best results by creating circles with specific gray values manually in an image editor, on top of the depth map, and it still looked creepy. Also, in this position the depth needs to do much more of the heavy lifting to make a person recognizable, yet depth is the dimension that is least expressive (0.85 mm vs 40 mm with default settings). There is a reason most actual portrait coins are in profile/side view, and I recommend sticking to that. If not, you're gonna have a bad time.

Also, setting the "Z resolution" to a lower value, like 5, can actually result in a more traditional coin-like effect, as modern coins usually do not have a fully smooth deep relief either, but multiple well-designed layers on top of each other. Key word is "well-designed" though, and this tool cannot help you with that part.

### Why the name "CoinMaster5000"?
It's the first name that came to mind, but I'll try to analyze why.

"Coin" because the main purpose of this app was to help me engrave coins on my desktop CNC machine.

"Master" because it works pretty well, so might as well pretend it has mastered its function (for marketing purposes).

"5000" because in the past, sometimes the year 2000 was used to make things sound futuristic. Then the actual year 2000 came and went, and all we got was planned obsolescence, enshittification, and subscription services. Anyway, the year 5000 is far enough away that everybody who is alive today will definitely be dead by then, so it is my way of future proofing the futuristic feel by ensuring nobody can ever tell me "hey, turns out the year 5000 isn't all that great either".

### Did you star your own GitHub repo?
Yes, if even the creator doesn't like their own repo, why would anyone else?