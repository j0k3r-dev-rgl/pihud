import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createController } from "./extension/src/controller.ts";

async function fixture(t: any) {
  const root = await mkdtemp(join(tmpdir(), "pihud-start-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  return root;
}

test("outside launcher sends a history-excluded command without losing quoted arguments", async (t) => {
  const root = await fixture(t);
  const herdr = join(root, "herdr");
  const capture = join(root, "command");
  await writeFile(herdr, `#!/bin/bash
if [[ "$1 $2" == 'workspace create' ]]; then
  printf '%s\\n' '{"result":{"root_pane":{"pane_id":"w-test:p1"}}}'
elif [[ "$1 $2" == 'pane run' ]]; then
  printf '%s' "$4" > "$CAPTURE"
fi
`, { mode: 0o755 });
  const argsFile = join(root, "args");
  const fakePi = join(root, "pi");
  await writeFile(fakePi, '#!/bin/bash\nprintf "%s\\n" "$@" > "$ARGS_FILE"\n', { mode: 0o755 });
  const result = spawnSync("bash", ["./start.sh", "space arg", "quote'arg"], {
    encoding: "utf8",
    env: { ...process.env, HERDR_ENV: "0", HERDR_BIN_PATH: herdr, PIHUD_BIN: "/bin/true", PIHUD_SHELL: fakePi, CAPTURE: capture },
  });
  assert.equal(result.status, 0, result.stderr);
  const command = await readFile(capture, "utf8");
  assert.match(command, /^ PIHUD_AUTO=1 /);
  assert.match(command, / exec /);
  // Execute only against a fake Pi executable, never an agent session.
  const rerun = spawnSync("bash", ["-c", command], {
    encoding: "utf8",
    env: { ...process.env, HERDR_ENV: "1", HERDR_PANE_ID: "w-test:p1", HERDR_BIN_PATH: herdr, PIHUD_SHELL: fakePi, ARGS_FILE: argsFile },
  });
  assert.equal(rerun.status, 0, rerun.stderr);
  assert.equal(await readFile(argsFile, "utf8"), "space arg\nquote'arg\n");
});

test("zsh ignore-space keeps ordinary history but excludes generated HUD command", async (t) => {
  const root = await fixture(t);
  const history = join(root, "history");
  let command = "";
  const controller = createController({
    pane: "w-test:p1", socket: "/tmp/test.sock", bin: "/bin/true", root,
    exec: async (args) => {
      if (args[1] === "split") return { result: { pane: { pane_id: "w-test:p2", terminal_id: "term-test" } } };
      if (args[1] === "run") command = args[3];
      return {};
    },
  });
  await controller.open(root);
  const result = spawnSync("zsh", ["-f", "-i"], {
    encoding: "utf8", env: { ...process.env, HISTFILE: history },
    input: ` HISTFILE=${JSON.stringify(history)}; HISTSIZE=100; SAVEHIST=100; setopt HIST_IGNORE_SPACE INC_APPEND_HISTORY\nprint ordinary-history-marker\n${command}\n`,
  });
  assert.equal(result.status, 0, result.stderr);
  const contents = await readFile(history, "utf8");
  assert.match(contents, /ordinary-history-marker/);
  assert.ok(!contents.includes("--pane"), contents);
  assert.ok(!contents.includes("/bin/true"), contents);
});
