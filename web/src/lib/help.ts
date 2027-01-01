// What each setting does, shown by the small i next to it. Each text is a few
// short paragraphs: what it does, what to choose, and what is easy to miss.
// Change them together with what the app does.

export interface Help {
  title: string
  text: string[]
}

const topics = {
  name: {
    title: 'Name',
    text: [
      'What this sandbox is called in the list on the start page, and in the commands for attaching to it from your own terminal.',
      'It is suggested from the template or repository until you type one yourself. Use 2–63 letters, numbers or hyphens, starting and ending with a letter or number. Two sandboxes cannot have the same name, so pick something that tells them apart, such as the project and what you are working on.',
    ],
  },
  repoMode: {
    title: 'GitHub repository',
    text: [
      'Decides what is in the project folder when Claude starts.',
      '“None” gives an empty folder. Nothing in it is saved anywhere else, so it is lost if the sandbox is deleted. “Existing” clones a repository you already have. “Create new” makes one on your GitHub account, adds a few starting files and pushes them.',
      'This is not about access. Every sandbox, also with “None”, can use the GitHub access you have stored to push and open pull requests. Which repositories that covers is chosen in Settings, under GitHub in sandboxes.',
    ],
  },
  repo: {
    title: 'Repository',
    text: [
      'The GitHub repository that is cloned into the project folder. Pick one of your own from the list, or type any owner/name that your GitHub access can read.',
      'The sandbox gets its own copy from GitHub. Changes on your computer that you have not pushed are not in it, and nothing on your computer is changed. Work done in the sandbox reaches GitHub when it is pushed.',
      'At the end of the launch the app checks that the sandbox can push, and tells you if it cannot.',
    ],
  },
  branch: {
    title: 'Branch',
    text: [
      'The branch that is checked out when the sandbox starts. Leave it on the default, usually main, to start something new. Choose another one to continue work that is already on GitHub.',
      'The branch has to exist on GitHub, or the clone fails. To work on a new branch, start from the default and ask Claude to create it. The other branches are fetched too, so you can switch later.',
    ],
  },
  repoName: {
    title: 'Repository name',
    text: [
      'The name of the new repository. It is created on your own GitHub account when you press Launch, and stays there when the sandbox is deleted.',
      'Use letters, numbers, dots, hyphens or underscores, without the owner in front. You cannot use the name of a repository you already have. The name of the sandbox is suggested from it, unless you have typed one yourself.',
    ],
  },
  repoDescription: {
    title: 'Description',
    text: [
      'One line about what the project is. GitHub shows it next to the repository name, and it is put under the title in the README.',
      'Claude can read the README, so a clear sentence here also helps it understand what you are building. You can leave it empty and change it on GitHub later.',
    ],
  },
  repoPublic: {
    title: 'Public',
    text: [
      'Decides who can see the new repository. When this is off it is private, so only you and the people you invite can see it. When it is on, anyone on the internet can read the code and its whole history.',
      'If you are unsure, leave it off. You can make a repository public on GitHub at any time, but something that has been public may already have been copied.',
    ],
  },
  agentsMd: {
    title: 'Starter AGENTS.md',
    text: [
      'AGENTS.md is a file with instructions for coding agents, which Claude reads at the start of every session. Use it for what is true for this project: how to build and test it, which conventions to follow and what to stay away from.',
      'It is part of the first commit, so it applies to everyone who works on the repository and to every new sandbox. You can change it later like any other file.',
      'For your own preferences, which should not be in the repository, use Instructions further down.',
    ],
  },
  size: {
    title: 'Size',
    text: [
      'How many processors and how much memory the sandbox has. More makes builds, tests and installations faster, and lets more run at the same time. It does not make Claude itself think faster.',
      'Docker charges per processor and hour for as long as the sandbox runs, also when nothing happens in it. A stopped sandbox costs nothing to run. “Included” is the free one that comes with the sbx + plan.',
      'The size cannot be changed after the launch. Small is enough for most projects. If you use a prebuilt template, keep its size, or the packages are installed from scratch.',
    ],
  },
  ttl: {
    title: 'Run for',
    text: [
      'A time limit, so that a forgotten sandbox does not go on costing money. It counts from the launch, and continues even while Claude is working. What happens at the end is set by “When time is up”.',
      'You can add time on the sandbox page while it runs, so start with what you think you need. With “No deadline”, only “Stop when idle” or you will stop it.',
      'Sandbox Studio keeps track of the time while it is running. If you close it, Docker takes over, but counts the full time again from when something was last connected.',
    ],
  },
  onTimeout: {
    title: 'When time is up',
    text: [
      '“Stop and keep the files” is like turning off a computer. Programs are closed and you stop paying for running it, but the files stay and you can start the sandbox again.',
      '“Delete everything” removes the sandbox for good. Nobody is asked first, and nothing checks for work that is not pushed. Choose it only for experiments, or when everything important is pushed to GitHub.',
      'This is only about the time limit. A sandbox that is stopped for being idle always keeps its files.',
    ],
  },
  idleStop: {
    title: 'Stop when idle',
    text: [
      'Stops the sandbox when nobody has used it for this long, to save money. The files are kept, and you can start it again. The page warns you 20 minutes ahead and has a button to keep it running.',
      'It counts as used while Claude or its subagents work, while someone types in a terminal, while VS Code or Cursor is connected and while something heavy runs, such as a build. Claude waiting for your answer counts as idle, and so does a web server that you only look at in the browser.',
      'This only works while Sandbox Studio is running on your computer. Otherwise the sandbox runs until its time is up.',
    ],
  },
  detachKeys: {
    title: 'Detach keys',
    text: [
      'The keys that take you out of Claude’s terminal without stopping it. Claude goes on working, and you can come back whenever you want. Press them one after the other: with Ctrl+X, Ctrl+D, first Ctrl+X and then Ctrl+D.',
      'They work in the browser, and in your own terminal with the attach command that the app gives you. Closing the browser tab does the same thing.',
      'Choose others if these clash with something you use. Under “Other…”, write them like ctrl-a,d.',
    ],
  },
  packages: {
    title: 'Packages',
    text: [
      'Languages, databases and tools that are installed while the sandbox is launched, so that Claude can build and test right away. Claude is told what is there. Some have a version to choose, and what a package needs is added for you.',
      'Choose what the project uses. Each one makes the launch a little longer, and you can install more later: ask Claude, or do it yourself in a shell.',
      'If you often use the same packages, save them as a template and press Prebuild on the Templates page. Launches from it then skip the installation. This does not work with the included size.',
    ],
  },
  model: {
    title: 'Model',
    text: [
      'Which Claude model does the work. Larger models handle harder tasks, but are slower and use up your plan’s limits sooner.',
      'Opus suits most coding. Sonnet is good for lighter, well-defined tasks, and Haiku for simple ones that should go fast. Fable is for the hardest and longest tasks, but on some plans it costs extra, and Claude may ask about that before it starts. With “Claude Code’s default”, Claude Code picks the one it recommends for your account.',
      'You get the newest version of the model you choose. To change it while you work, type /model in Claude.',
    ],
  },
  effort: {
    title: 'Effort',
    text: [
      'How much Claude thinks before it answers or acts. More effort helps with tricky bugs, design and work where details matter, but takes longer and uses more of your plan’s limits.',
      '“Default” uses the level that is recommended for the model and is right for most work. Go lower for small, quick changes. Go higher when Claude misses things or the problem is hard. “Maximum” can overthink easy tasks.',
      'To change it while you work, type /effort in Claude. Unless this is “Default”, new sessions go back to the level you choose here. “Maximum” is fixed: /effort cannot change it, and subagents use it too.',
    ],
  },
  permissions: {
    title: 'Permissions',
    text: [
      'How much Claude may do without asking you. “Work without asking” lets it edit files and run commands on its own, which fits a first task that you leave it alone with. The sandbox is separate from your computer, but Claude can still use the network and push to your GitHub repositories.',
      '“Auto” also works on its own, but a safety check looks at the actions and stops risky ones. “Edit files freely” asks before most commands. “Plan first” looks around and shows you a plan before it changes anything. “Ask before each action” asks before every edit and most commands.',
      'When Claude asks, it waits for you, and a waiting sandbox counts as idle. Press Shift+Tab in Claude to switch while you work. “Work without asking” is only available there if you choose it here.',
    ],
  },
  sign: {
    title: 'Sign commits',
    text: [
      'Puts a signature on each commit that shows it was made with your key. GitHub marks such commits as Verified, and some repositories only accept signed ones.',
      'The app has made a key just for this. For the mark to show, the key has to be added to your GitHub account, which the app helps you with on the start page, and the email address of the commits has to belong to your account. Settings shows which one is used.',
      'The key is copied into the sandbox. It gives no access to your repositories, but a program in the sandbox could sign commits as you. Turn this off if you do not trust what will run there.',
    ],
  },
  attribution: {
    title: 'Let Claude credit itself',
    text: [
      'Claude Code normally adds a “Co-Authored-By” line to its commits and “Generated with Claude Code” to its pull requests. This decides if the app turns that off.',
      'When it is off, commits and pull requests have only your name. Turn it on if your team or the project wants to see when AI has been used.',
      'Off applies to everything Claude does in this sandbox, whatever the settings in the repository say. On leaves it to Claude Code and those settings. Commits that are already made are not changed.',
    ],
  },
  instructions: {
    title: 'Instructions',
    text: [
      'What Claude should always keep in mind in this sandbox, for example “Answer in Swedish”, “Write the test first” or “Ask before adding a library”. Claude reads it at the start of every session.',
      'It is saved in Claude’s own folder in the sandbox and never ends up in your repository. That makes it the place for your personal way of working. Rules that everyone on the project should follow belong in the AGENTS.md of the repository, which Claude also reads.',
      'For what you want done right now, use First task.',
    ],
  },
  firstPrompt: {
    title: 'First task',
    text: [
      'The first message to Claude. It is sent at the end of the launch, and Claude starts working even if you are not there. That also happens if a package or a setup command has failed, so mention what Claude cannot do without.',
      'Write it as you would in the chat: what you want done, where to look and how you can tell that it is finished. If you want to leave Claude to it, set Permissions to “Work without asking” or “Auto”. Otherwise it may soon stop and wait for an answer.',
      'Leave it empty to open the sandbox and start the conversation yourself.',
    ],
  },
  env: {
    title: 'Environment variables',
    text: [
      'Names and values that every program in the sandbox can read, such as DATABASE_URL or an API key that your project needs. They are set when the sandbox is created, so they are there for the setup commands too.',
      'Claude, and everything it runs, can read them. Use keys made for testing, with as little access as possible. You do not need to add logins for Claude or GitHub, since the sandbox already has them.',
      'If you save a template, the values are stored as plain text on your computer, and they are in the file if you export the template to share it.',
    ],
  },
  setup: {
    title: 'Setup commands',
    text: [
      'Commands that get the project ready, such as installing its libraries or filling a database. They run once during the launch, in the project folder, after the packages and repository are in place and before Claude gets its first task.',
      'They are run as a Bash script that stops at the first error. Nobody can answer questions, so use options like --yes. If something fails you still get the sandbox, and you can try again from that step. Write commands that can be run twice.',
      'Programs that keep running, like a web server, do not belong here. The launch would wait for them.',
    ],
  },
  allow: {
    title: 'Also allow these hosts',
    text: [
      'Hosts on the internet that the sandbox may contact, in addition to those your Docker account allows. Write one per line, with the port if you know it: api.example.com:443.',
      'You only need this if your Docker account blocks hosts by default. Then the hosts for your packages are added for you, and you fill in the rest, such as an API that the project uses. If your account allows everything, this changes nothing.',
      'If you miss one, the sandbox page lists what was blocked under Network, with a button to allow it.',
    ],
  },
  deny: {
    title: 'Block these hosts',
    text: [
      'Hosts on the internet that nothing in the sandbox may contact, neither Claude nor the programs it runs. Write one per line, such as ads.example.com. Use it to keep the sandbox away from, for example, a production server.',
      'Blocking wins over allowing, so a host that is in both lists is blocked. Everything else that your Docker account allows still works.',
      'If you block something that turns out to be needed, you can allow it under Network on the sandbox page. It can take a few minutes before that works. A pattern, such as *.example.com, has no exceptions: to allow one of its hosts, the whole pattern has to be removed. Rules in your Docker account that block a host can only be changed at Docker.',
    ],
  },
} satisfies Record<string, Help>

export type Topic = keyof typeof topics
export const help: Record<Topic, Help> = topics
