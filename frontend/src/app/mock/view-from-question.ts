/**
 * PROTOTYPE (look and feel only, may be deleted): mock suggestions for "Create a Unified view from a question".
 * A real version would ask an LLM with a syntax reference per Connector; this one picks a subject and a country
 * from the question with a few rules and fills per-Connector templates. Not used by any real data flow.
 */
import type { ConnectorId } from './query-tree';

export type SuggestionConfidence = 'high' | 'medium' | 'low';

/** One Connector's suggested Query. */
export interface QuestionSuggestion {
  connector: ConnectorId;
  /** False when the Connector cannot be used (disabled, or no working API key). */
  available: boolean;
  unavailableReason?: string;
  /** Suggested on or off (the user decides). */
  include: boolean;
  query: string;
  explanation: string;
  warnings: string[];
  confidence: SuggestionConfidence;
  /** Whether IntelCron can estimate the quota cost (only Shodan for now: an empty state for the others). */
  costKnown: boolean;
}

/** The suggested Unified view: its name, defaults and one suggestion per Connector. */
export interface ViewSuggestion {
  name: string;
  schedule: string;
  labels: string[];
  suggestions: QuestionSuggestion[];
}

/** Example questions shown in the dialog. */
export const QUESTION_EXAMPLES = [
  'Danfoss refrigeration controllers exposed in the Netherlands',
  'Siemens S7 PLCs reachable from the internet in Germany',
  'Phishing pages imitating DigiD',
] as const;

const COUNTRIES: Record<string, string> = {
  netherlands: 'NL',
  dutch: 'NL',
  germany: 'DE',
  german: 'DE',
  belgium: 'BE',
  france: 'FR',
  'united kingdom': 'GB',
  uk: 'GB',
};

const STOP_WORDS = new Set(
  'the a an in on of for and or with to from by exposed reachable internet online devices device hosts pages page find show all any'.split(
    ' ',
  ),
);

function countryOf(question: string): string | undefined {
  const q = question.toLowerCase();
  return Object.entries(COUNTRIES).find(([name]) => new RegExp(`\\b${name}\\b`).test(q))?.[1];
}

/** The quoted phrase, else the capitalized words that are not countries, else the first longer word. */
function subjectOf(question: string): string {
  const quoted = /"([^"]+)"/.exec(question)?.[1];
  if (quoted) {
    return quoted;
  }
  const words = question.split(/\s+/).map((w) => w.replace(/[^\p{L}\p{N}-]/gu, ''));
  const capitalized = words.filter(
    (w) => /^\p{Lu}/u.test(w) && !COUNTRIES[w.toLowerCase()] && !STOP_WORDS.has(w.toLowerCase()),
  );
  if (capitalized.length) {
    return capitalized.slice(0, 2).join(' ');
  }
  return words.find((w) => w.length > 3 && !STOP_WORDS.has(w.toLowerCase())) ?? 'example';
}

/** A port mentioned in a refinement ("only port 102"), if any. */
function portOf(text: string): string | undefined {
  return /\bport\s*(\d{1,5})\b/i.exec(text)?.[1];
}

/**
 * Mock "translation" of a question (and optional refinement) into one suggestion per Connector. Deterministic, so
 * the prototype looks the same every time.
 */
export function suggestViewFromQuestion(question: string, refinement = ''): ViewSuggestion {
  const subject = subjectOf(question);
  const cc = countryOf(question);
  const port = portOf(refinement);
  const worldwide = cc ? [] : ['No country in your question: this searches worldwide.'];
  const refined = refinement.trim() ? [`Refined: "${refinement.trim()}".`] : [];

  const shodan: QuestionSuggestion = {
    connector: 'shodan',
    available: true,
    include: true,
    query: [`"${subject}"`, cc && `country:${cc}`, port && `port:${port}`]
      .filter(Boolean)
      .join(' '),
    explanation: `Matches banners mentioning "${subject}"${cc ? `; country:${cc} limits it to that country` : ''}${port ? `; port:${port} keeps only that service` : ''}.`,
    warnings: [...worldwide, ...refined],
    confidence: 'high',
    costKnown: true,
  };
  const censys: QuestionSuggestion = {
    connector: 'censys',
    available: true,
    include: true,
    query: [
      `services.software.vendor: "${subject}"`,
      cc && `location.country_code: "${cc}"`,
      port && `services.port: ${port}`,
    ]
      .filter(Boolean)
      .join(' and '),
    explanation: `Hosts with software from "${subject}"${cc ? ` located in ${cc}` : ''}.`,
    warnings: [
      `Censys may record the vendor under another name (e.g. "${subject} A/S"), so this can miss hosts.`,
      ...worldwide,
    ],
    confidence: 'medium',
    costKnown: false,
  };
  const urlscan: QuestionSuggestion = {
    connector: 'urlscan',
    available: true,
    include: false,
    query: [`page.title:"${subject}"`, cc && `page.country:${cc}`].filter(Boolean).join(' AND '),
    explanation: 'Scanned web pages whose title mentions it. urlscan sees web pages, not devices.',
    warnings: [
      'Off by default: better suited to phishing and look-alike sites than to exposed devices.',
    ],
    confidence: 'low',
    costKnown: false,
  };
  const virustotal: QuestionSuggestion = {
    connector: 'virustotal',
    available: false,
    unavailableReason: 'Not set up: searching VirusTotal needs a premium API key.',
    include: false,
    query: '',
    explanation: '',
    warnings: [],
    confidence: 'low',
    costKnown: false,
  };

  const name = question
    .trim()
    .replace(/^\p{Ll}/u, (c) => c.toUpperCase())
    .slice(0, 60);
  return {
    name,
    schedule: 'Every 6 hours',
    labels: [subject, ...(cc ? [cc] : [])],
    suggestions: [shodan, censys, urlscan, virustotal],
  };
}
