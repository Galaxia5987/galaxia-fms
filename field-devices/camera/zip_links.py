#!/usr/bin/env python3
"""Makes the links of the guides work in the galaxia-cameras folder, where most of the repository is missing.

  zip_links.py <repository> <galaxia-cameras folder> <guide in the repository>=<its copy in the folder> ...

A link to a file that is in the folder leads to that copy. Any other link leads to the documentation site, or to
GitHub for what is not a page of the site. A link to something that is nowhere stops the build.
"""
import os
import re
import sys

SITE = "https://fms.galaxia5987.com/"
GITHUB = "https://github.com/Galaxia5987/galaxia-fms/tree/main/"
LINK = re.compile(r"(!?\[[^\]]*\]\()([^)\s#]+)(#[^)\s]*)?(?=[)\s])")


def main(repository, folder, pairs):
    copies = dict(pair.split("=", 1) for pair in pairs)
    missing = []

    def place(target):
        """Where a file of the repository is in the folder, or None."""
        if target in copies:
            return copies[target]
        if target.startswith("docs/images/") and os.path.isfile(os.path.join(folder, target)):
            return target
        beside = "field-devices/camera/"
        if target.startswith(beside) and os.path.exists(os.path.join(folder, target[len(beside):])):
            return target[len(beside):]
        return None

    for guide, copy in copies.items():
        def change(link):
            start, address, part = link[1], link[2], link[3] or ""
            if re.match(r"[a-z]+:", address):
                return link[0]
            target = os.path.normpath(os.path.join(os.path.dirname(guide), address))
            here = place(target)
            if here:
                return start + os.path.relpath(here, os.path.dirname(copy) or ".") + part
            if start.startswith("!") or not os.path.exists(os.path.join(repository, target)):
                missing.append(f"{guide}: {address}")
                return link[0]
            if target.startswith("docs/") and target.endswith(".md"):
                page = re.sub(r"(^|/)index$", r"\1", target[len("docs/"):-len(".md")])
                return start + SITE + page + ("/" if page and not page.endswith("/") else "") + part
            return start + GITHUB + target + part

        path = os.path.join(folder, copy)
        with open(path, encoding="utf-8", newline="") as file:
            text = file.read()
        with open(path, "w", encoding="utf-8", newline="") as file:
            file.write(LINK.sub(change, text))
    if missing:
        sys.exit("These links of the guides lead nowhere:\n  " + "\n  ".join(missing))


main(sys.argv[1], sys.argv[2], sys.argv[3:])
