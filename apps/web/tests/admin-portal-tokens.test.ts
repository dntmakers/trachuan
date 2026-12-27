import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import postcss from "postcss";
import { describe, expect, it } from "vitest";

const publicCSS = readFileSync(
  fileURLToPath(new URL("../app/assets/tokens.css", import.meta.url)),
  "utf8",
);
const adminCSS = readFileSync(
  fileURLToPath(
    new URL(
      "../../server/internal/adminportal/static/admin.css",
      import.meta.url,
    ),
  ),
  "utf8",
);
const names =
  `page card mist ink muted line control primary primary-fill primary-hover on-primary ring seal danger danger-bg danger-line note-warn ink-in-force stamp-in-force-bg ink-partial stamp-partial-bg stamp-neutral-border`
    .split(" ")
    .map((name) => `--color-${name}`)
    .concat([
      "--radius-md",
      "--radius-input",
      "--radius-pill",
      "--type-account-title",
      "--type-card-heading",
    ]);

function tokens(css: string, media?: string) {
  const values: Record<string, string> = {};
  postcss.parse(css).walkDecls((decl) => {
    if (!names.includes(decl.prop)) return;
    const parent = decl.parent;
    const rule = parent?.type === "rule" ? parent : undefined;
    const container = rule?.parent;
    const condition =
      container?.type === "atrule" && container.name === "media"
        ? container.params.replace(/\s/g, "")
        : undefined;
    if (
      condition === media &&
      (rule?.selector === ":root" ||
        (parent?.type === "atrule" && parent.name === "theme"))
    )
      values[decl.prop] = decl.value.toLowerCase();
  });
  return values;
}

function contrast(a: string, b: string) {
  const luminance = (hex: string) => {
    const channels = hex.match(/[\da-f]{2}/gi);
    if (!channels || channels.length !== 3) throw new Error(`Invalid color ${hex}`);
    const rgb = channels.map((channel) => {
      const value = parseInt(channel, 16) / 255;
      return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * rgb[0]! + 0.7152 * rgb[1]! + 0.0722 * rgb[2]!;
  };
  const values = [luminance(a), luminance(b)].sort((x, y) => x - y);
  return (values[1]! + 0.05) / (values[0]! + 0.05);
}

describe("admin portal shared tokens", () => {
  for (const theme of [undefined, "(prefers-color-scheme:dark)"]) {
    it(`meets contrast for element pairs ${theme ?? "light"}`, () => {
      const colors = { ...tokens(adminCSS), ...tokens(adminCSS, theme) };
      for (const [foreground, fill, border] of [
        ["muted", "mist", "stamp-neutral-border"],
        ["ink", "mist", "control"],
        ["ink-in-force", "stamp-in-force-bg", "ink-in-force"],
        ["danger", "danger-bg", "danger"],
        ["ink-partial", "stamp-partial-bg", "ink-partial"],
      ]) {
        expect(contrast(colors[`--color-${foreground}`]!, colors[`--color-${fill}`]!)).toBeGreaterThanOrEqual(4.5);
        expect(contrast(colors[`--color-${border}`]!, colors[`--color-${fill}`]!)).toBeGreaterThanOrEqual(3);
      }
    });
  }
  for (const [media, adminMedia] of [
    [undefined, undefined],
    ["(prefers-color-scheme:dark)", "(prefers-color-scheme:dark)"],
    ["(width<768px)", "(max-width:767px)"],
  ]) {
    it(`matches public values for ${media ?? "default"}`, () => {
      const expected = tokens(publicCSS, media);
      const actual = tokens(adminCSS, adminMedia);
      expect(Object.keys(expected)).not.toHaveLength(0);
      for (const name of names) {
        if (media && !(name in expected)) continue;
        expect(actual[name], name).toBe(expected[name]);
      }
    });
  }
});
