import { describe, it, expect } from "vitest";
import { render } from "@testing-library/svelte";
import YamlEditor from "./YamlEditor.svelte";

describe("YamlEditor", () => {
  it("shows values with $ patterns as they are (Compose escapes with $$)", () => {
    const { container } = render(YamlEditor, { value: "command: echo $$HOME $& $1\nlist:\n  - $$x\n" });
    const text = container.querySelector("pre").textContent;
    expect(text).toContain("echo $$HOME $& $1");
    expect(text).toContain("- $$x");
  });
});
