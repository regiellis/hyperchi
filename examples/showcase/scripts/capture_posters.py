"""Capture the still images behind the page heads and the filter lab.

They are the first frame of each WebGL stage, read from the canvas itself, so the
poster and the live picture line up. Run from examples/showcase against a running
server, after changing a filter or a framing in static/js:

    uv run --with playwright,pillow python scripts/capture_posters.py
"""
import base64
import io
import os
import shutil
from pathlib import Path

from PIL import Image
from playwright.sync_api import sync_playwright

BASE = os.environ.get("SHOWCASE_URL", "http://localhost:9999").rstrip("/")
CHROME = os.environ.get("CHROME_PATH") or shutil.which("google-chrome") or shutil.which("chromium")
OUT = Path("static/img/heads")

# name, page, stage size in CSS pixels, output size
SHOTS = [
    ("terminal", "/experiments", (1920, 640), (1600, 533)),
    ("contour", "/tools", (1920, 640), (1600, 533)),
    ("halftone", "/showcase", (1920, 640), (1600, 533)),
    ("terminal-mobile", "/experiments", (430, 640), (645, 960)),
    ("contour-mobile", "/tools", (430, 640), (645, 960)),
    ("halftone-mobile", "/showcase", (430, 640), (645, 960)),
    ("lens", "/experiments/lens", (800, 800), (1200, 1200)),
]
# Reading the canvas back needs a buffer that survives the frame.
KEEP = """
const real = HTMLCanvasElement.prototype.getContext;
HTMLCanvasElement.prototype.getContext = function (kind, options) {
  return real.call(this, kind, { ...options, preserveDrawingBuffer: true });
};
"""

with sync_playwright() as p:
    browser = p.chromium.launch(executable_path=CHROME, headless=True, args=["--no-sandbox", "--enable-unsafe-swiftshader"])
    for name, path, (width, height), size in SHOTS:
        # Two device pixels let the stage reach its own cap of 1.5.
        page = browser.new_page(viewport={"width": max(width, 430), "height": 900}, device_scale_factor=2)
        page.add_init_script(KEEP)
        page.goto(BASE + path, wait_until="load")
        page.add_style_tag(content=f".page-head,.lens-stage{{height:{height}px!important;min-height:0!important;max-height:none!important;width:{width}px!important;box-sizing:border-box}}")
        if width < 768:
            page.get_by_role("button", name="Play motion").click()
        page.wait_for_selector(".sculpture.ready", state="attached")
        page.wait_for_timeout(900)
        data = page.locator(".sculpture canvas").evaluate("(c) => c.toDataURL('image/png')")
        image = Image.open(io.BytesIO(base64.b64decode(data.split(",", 1)[1]))).convert("RGB")
        print(name, image.size)
        image.resize(size, Image.LANCZOS).save(OUT / f"{name}.webp", quality=58, method=6)
        page.close()
    browser.close()
