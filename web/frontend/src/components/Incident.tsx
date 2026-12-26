import type { Incident } from '../api/types';

// Returns the URL only if it is http or https. The URL comes from a probe, and a
// javascript: URL could run code in the dashboard if React didn't block it.
function webURL(url: string | undefined): string | undefined {
  if (!url || !URL.canParse(url)) return undefined;
  const { protocol, href } = new URL(url);
  return protocol === 'http:' || protocol === 'https:' ? href : undefined;
}

export function IncidentSummary({ incident }: { incident: Incident }) {
  const url = webURL(incident.url);
  return (
    <span className="text-sm text-gray-700 min-w-0 break-words">
      {incident.summary}
      {url && (
        <a
          href={url}
          target="_blank"
          rel="noopener noreferrer"
          className="ml-1 text-blue-600 hover:text-blue-800"
          aria-label={`Open ${incident.summary}`}
        >
          ↗
        </a>
      )}
    </span>
  );
}

export function AcknowledgeIncidentButton({ incident, onClick }: { incident: Incident; onClick: () => void }) {
  return (
    <button
      onClick={onClick}
      className="px-2 py-0.5 text-xs bg-gray-100 text-gray-700 rounded hover:bg-gray-200"
      aria-label={`Acknowledge ${incident.summary}`}
    >
      Acknowledge
    </button>
  );
}
