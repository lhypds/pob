import React from "react";
import styles from "./commands.module.css";

// Set the way psl sets its options: the thing named, a line to type, and what
// it does. The commands are code, not copy — they read the same in every
// language, so they live here and the strings file carries only what is said
// about them, one detail per command, in this order.
const COMMANDS = [
  { name: "launch", command: 'pob launch "Work laptop"' },
  { name: "start", command: "pob start" },
  { name: "check", command: "pob check && pob launch --start" },
  { name: "mcp", command: "pob mcp start" },
];

const Commands = ({ t }) => (
  <div className={styles.commands}>
    {COMMANDS.map((entry, index) => (
      <div key={entry.name}>
        <div className={styles.name}>{entry.name}</div>
        <pre className={styles.command}>{entry.command}</pre>
        <p className={styles.detail}>{t.details[index]}</p>
      </div>
    ))}
  </div>
);

export default Commands;
