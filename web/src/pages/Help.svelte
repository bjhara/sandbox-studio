<script lang="ts">
  import type { Meta } from '../lib/api'
  import { dollars, keyLabel } from '../lib/format'

  // An overview, not a manual. What a single setting does is in lib/help.ts.
  let { meta }: { meta: Meta } = $props()
  const small = $derived(meta.sizes.find((s) => s.id === 'small'))
</script>

<article>
  <h1>Help</h1>
  <p class="lead">
    Sandbox Studio gives Claude Code a computer of its own to work on. You choose what it needs, press Launch and leave it to work, while you do something else.
  </p>
  <p>
    Such a computer is called a <em>sandbox</em>. It runs in Docker’s cloud, apart from your own computer, and has Claude Code, git and Docker from the start. You can add programming languages, databases and a GitHub repository. Have as many as you like, for example one for each task, and throw them away when you are done.
  </p>
  <p>
    The app itself runs on your computer, and only there. It uses your own accounts at Docker, Claude and GitHub.
  </p>

  <h2>Get started</h2>
  <ol>
    <li><strong>Log in.</strong> The <a href="/">start page</a> lists what is missing, with a button for each. You mostly do this once. <a href="/settings">Settings</a> has the same list, and shows if something has to be done again, such as when a GitHub token has expired.</li>
    <li><strong>Pick a template</strong> on the start page, or start <a href="/new">from scratch</a>. A template is a set of choices that are already made, such as the packages for a web app.</li>
    <li><strong>Choose a GitHub repository</strong>, one that you have or a new one. You can do without, but then the work is only in the sandbox. The other settings have sensible values. Press the i next to a setting to read what it does.</li>
    <li><strong>Write a first task</strong>, if you already know what you want done. Claude starts on it as soon as the sandbox is ready.</li>
    <li><strong>Press Launch.</strong> You can follow each step. The more packages, the longer it takes. Then open the sandbox, and Claude is there.</li>
  </ol>

  <h2>Work with Claude</h2>
  <p>
    The page of a sandbox shows Claude Code in a terminal. Type to it as you would on your own computer. Shift+Enter or Ctrl+Enter starts a new line, and Enter sends. To leave, just close the tab or press {keyLabel(meta.defaults.detachKeys)}, unless you chose other keys. Claude goes on working, also if you turn off your computer.
  </p>
  <p>
    It does so until the time is up that you chose under <em>Run for</em>. Then the sandbox stops, or is deleted if you chose that, even in the middle of a task. Press <em>Add 1 h</em> if Claude needs longer.
  </p>
  <p>
    The <a href="/">list of sandboxes</a> shows where Claude is working, is done or needs an answer. Tick <em>Notify me</em> above the list, and keep the page open, to hear about it while you do other things.
  </p>
  <p>Around the terminal there is more that you may need:</p>
  <ul>
    <li><strong>Open a shell</strong> to run commands yourself, beside Claude.</li>
    <li><strong>Your own terminal, SSH and VS Code</strong>, if you would rather not work in the browser.</li>
    <li><strong>Public web address</strong>, to try a web app that runs in the sandbox. Anyone who has the address can open it.</li>
    <li><strong>Network</strong>, which shows hosts that were blocked and lets you allow them.</li>
  </ul>

  <h2>Keep your work</h2>
  <p>
    Files that Claude makes are in the sandbox and nowhere else until they are pushed to GitHub. So ask Claude to commit and push, or to open a pull request, before you let go of a sandbox. That takes a repository. If you started without one, Claude can create it, unless you have limited sandboxes to certain repositories.
  </p>
  <p>
    <strong>Stop</strong> is like turning off a computer: the files are kept, and you can start it again. <strong>Delete</strong> removes everything for good. Both can tell you first if there is work that is not pushed. If you have chosen that a sandbox is deleted when its time is up, nobody asks.
  </p>

  <h2>What it costs</h2>
  <p>
    Docker charges {dollars(meta.pricePerCpuHour)} per processor and hour while a sandbox runs, even when nothing happens in it. {#if small}The size small has {small.cpus} processors, so it costs {dollars(small.cpus * meta.pricePerCpuHour)} per hour.{/if} A stopped sandbox costs nothing to run. What Claude does is paid through your Claude login, as on your own computer.
  </p>
  <p>
    Two settings keep the cost down. <em>Run for</em> is a time limit, and <em>Stop when idle</em> stops a sandbox where Claude has nothing to do, or has waited too long for your answer. The files are kept. Keep Sandbox Studio running for this to work well: without it nothing stops for being idle, and Docker counts the time limit from when the sandbox was last used.
  </p>

  <h2>Save time with templates</h2>
  <p>
    If you often make the same choices, press <em>Save as template</em> when you set up a sandbox. It saves everything except the name and which repository to use. On the <a href="/templates">Templates</a> page you can change your templates, and export one to share it. The file holds all your choices, also the values of variables, so look for secrets in it first.
  </p>
  <p>
    <strong>Prebuild</strong> installs the packages of a template once and keeps the result with Docker. New sandboxes from it are then ready sooner.
  </p>

  <h2>Stay safe</h2>
  <p>
    Claude may normally do what it wants in a sandbox without asking, and that is the point: it cannot touch the files on your computer. But it can use the internet and your GitHub access. So let sandboxes reach only the repositories they need, under <em>GitHub in sandboxes</em> in <a href="/settings">Settings</a>, and do not give them passwords or keys that matter.
  </p>

  <h2>If something goes wrong</h2>
  <ul>
    <li><strong>A launch stops.</strong> The step that failed says why. Fix that and press <em>Try again from there</em>. This also works if the app was closed in the middle.</li>
    <li><strong>A sandbox has stopped.</strong> Its time was up, or it was idle. Press <em>Start</em> to go on where you were.</li>
    <li><strong>Something cannot be reached from a sandbox.</strong> Look under <em>Network</em> on its page. It can take a few minutes before a change there works.</li>
    <li><strong>None of this helps.</strong> <a href="/api/log" target="_blank">The log</a> shows what the app has done.</li>
  </ul>
</article>

<style>
  article { max-width: 42rem; line-height: 1.6; }
  .lead { margin-top: 0.75rem; font-size: 1.15rem; line-height: 1.5; }
  p { margin-top: 0.75rem; }
  h2 { margin-top: 2rem; font-size: 1.2rem; }
  ol, ul { margin: 0.75rem 0 0; padding-left: 1.4rem; display: grid; gap: 0.5rem; }
  li::marker { color: var(--muted); }
</style>
