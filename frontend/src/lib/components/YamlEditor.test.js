import { describe, it, expect } from "vitest";
import { render, fireEvent } from "@testing-library/svelte";
import YamlEditor from "./YamlEditor.svelte";

describe("YamlEditor", () => {
  it("shows values with $ patterns as they are (Compose escapes with $$)", () => {
    const { container } = render(YamlEditor, { value: "command: echo $$HOME $& $1\nlist:\n  - $$x\n" });
    const text = container.querySelector("pre").textContent;
    expect(text).toContain("echo $$HOME $& $1");
    expect(text).toContain("- $$x");
  });

  it("highlights what is typed and what is given to it later", async () => {
    const { container, rerender } = render(YamlEditor, { value: "a: 1" });
    const key = () => container.querySelector("pre .yaml-key").textContent;
    await fireEvent.input(container.querySelector("textarea"), { target: { value: "typed: 2" } });
    expect(key()).toBe("typed");
    await rerender({ value: "given: 3" });
    expect(key()).toBe("given");
  });

  it("puts two spaces where Tab is pressed", async () => {
    const { container } = render(YamlEditor, { value: "ab" });
    const textarea = container.querySelector("textarea");
    textarea.selectionStart = textarea.selectionEnd = 1;
    await fireEvent.keyDown(textarea, { key: "Tab" });
    expect(textarea.value).toBe("a  b");
  });
});
