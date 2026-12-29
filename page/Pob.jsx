import React, { useEffect } from "react";
import meta from "./meta.json";
import { useStrings } from "./strings";
import { useRelease } from "./release";
import LanguageSwitcher from "./LanguageSwitcher";
import Macro from "./Macro";
import Commands from "./Commands";
import Install from "./Install";
import { CAPABILITY_ICONS } from "./icons";
import styles from "./pob.module.css";
import SHOT from "./assets/pob-overlay.webp";

const { github } = meta.repositories[0];
const cliDocs = `/pob/docs?content=${encodeURIComponent("[note]01_Pob:07_CLI.md")}`;

const macroDocs = "/pob/macropsl/docs";

const Pob = () => {
  const { t, language, languages, setLanguage } = useStrings();
  const { platform, version, platforms, arch, arches, setArch, hrefFor, href, releasesHref } = useRelease();

  useEffect(() => {
    document.title = t.title;
  }, [t]);

  const label = platform
    ? t.downloadFor.replace("{platform}", t.platformNames[platform])
    : t.download;

  return (
    <div className={styles.page}>
      <nav className={styles.topbar}>
        <a className={styles.home} href="/">gcc³</a>
        <span className={styles.crumb}>/</span>
        <a className={styles.home} href="/apps">apps</a>
        <span className={styles.crumb}>/</span>
        <span className={styles.crumb}>pob</span>
        <LanguageSwitcher language={language} languages={languages} onChange={setLanguage} />
      </nav>

      <header className={styles.hero}>
        <div className={styles.heroText}>
          <div className={styles.eyebrow}>{t.eyebrow}</div>
          <h1 className={styles.wordmark}>Pob</h1>
          {/* A heading, not a paragraph: it is the line that says what a name
              as short as this one means, to a reader and to a crawler alike. */}
          <h2 className={styles.tagline}>{t.tagline}</h2>
          <p className={styles.lede}>{t.lede}</p>
          <div className={styles.actions}>
            <a className={styles.primary} href={href}>{label}</a>
            <a className={styles.secondary} href={github} target="_blank" rel="noopener">{t.source}</a>
            <a className={styles.secondary} href="/pob/docs">{t.docs}</a>
          </div>
          <div className={styles.platforms}>
            <span>
              {platforms.map((name, index) => (
                <React.Fragment key={name}>
                  {index > 0 && <span className={styles.dot}>·</span>}
                  <a className={styles.platform} href={hrefFor(name)}>{t.platformNames[name]}</a>
                </React.Fragment>
              ))}
              {version && (
                <>
                  <span className={styles.dot}>·</span>
                  <span>{`v${version}`}</span>
                </>
              )}
            </span>
            {arches.length > 1 && (
              <span className={styles.arches} role="group" aria-label={t.archLabel}>
                {arches.map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    data-track="arch"
                    data-track-value={item.id}
                    className={item.id === arch ? styles.archOn : styles.arch}
                    aria-pressed={item.id === arch}
                    onClick={() => setArch(item.id)}
                  >
                    {item.label}
                  </button>
                ))}
              </span>
            )}
          </div>
        </div>
        <figure className={styles.shot}>
          <img src={SHOT} alt={t.shotAlt} />
        </figure>
      </header>

      <section className={styles.sectionFlush}>
        <h2 className={styles.label}>{t.capabilitiesTitle}</h2>
        <dl className={styles.capabilities}>
          {t.capabilities.map((item, i) => (
            <div className={styles.capability} key={item.term}>
              <dt className={styles.term}>{CAPABILITY_ICONS[i]}{item.term}</dt>
              <dd className={styles.detail}>{item.detail}</dd>
            </div>
          ))}
        </dl>
      </section>

      <section className={styles.section}>
        <h2 className={styles.label}>{t.macroTitle}</h2>
        <p className={styles.sectionLede}>
          {t.macroLedeBefore}
          <code className={styles.inline}>::</code>
          {t.macroLedeMiddle}
          <em>{t.macroLedeEmphasis}</em>
          {t.macroLedeAfter}
        </p>
        <Macro t={t.macro} />
        <p className={styles.footnote}>
          {t.footnoteBefore}
          <a className={styles.link} href="/psl">PSL</a>
          {t.footnoteAfter}
        </p>
        <p className={styles.footnote}>
          {t.macroNoteBefore}
          <a className={styles.link} href={macroDocs} target="_blank" rel="noopener">{t.macroNoteLink}</a>
          {t.macroNoteAfter}
        </p>
      </section>

      <section className={styles.section}>
        <h2 className={styles.label}>{t.waysTitle}</h2>
        <div className={styles.ways}>
          {t.ways.map((way) => (
            <div className={styles.way} key={way.name}>
              <h3 className={styles.wayName}>{way.name}</h3>
              <p className={styles.wayBody}>{way.body}</p>
            </div>
          ))}
        </div>
      </section>

      <section className={styles.section} id="commands">
        <h2 className={styles.label}>{t.commandsTitle}</h2>
        <p className={styles.sectionLede}>{t.commandsLede}</p>
        <Commands t={t.commands} />
        <p className={styles.footnote}>
          {t.commandsNoteBefore}
          <a className={styles.link} href={cliDocs} target="_blank" rel="noopener">{t.commandsNoteLink}</a>
          {t.commandsNoteAfter}
        </p>
      </section>

      <section className={styles.section} id="install">
        <h2 className={styles.label}>{t.startTitle}</h2>
        <Install t={t.install} platform={platform} releasesHref={releasesHref} />
        <ol className={styles.steps}>
          {t.steps.map((step) => (
            <li key={step.lead}>
              <strong>{step.lead}</strong>{step.body}
            </li>
          ))}
        </ol>
      </section>

      <footer className={styles.footer}>
        <div className={styles.footerLinks}>
          <a href={github} target="_blank" rel="noopener">GitHub</a>
          <a href={releasesHref} target="_blank" rel="noopener">{t.releases}</a>
          <a href="/psl">PSL</a>
          <a href="/">gcc³</a>
        </div>
        <div className={styles.copyright}>© 2026 gcc3.com</div>
      </footer>
    </div>
  );
};

export default Pob;
