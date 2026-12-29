import ReactMarkdown from 'react-markdown';
import rehypeRaw from 'rehype-raw';
import rehypeSanitize from 'rehype-sanitize';

// ProbeMessage renders a probe's Markdown message. Messages can contain text from
// strangers, such as PR titles, and a script in that text could read the admin
// token, so rehypeSanitize removes HTML that can run scripts. It must come after
// rehypeRaw, because it drops all HTML that hasn't been parsed yet, even harmless
// tags.
export function ProbeMessage({ message }: { message: string }) {
  return (
    <ReactMarkdown
      rehypePlugins={[rehypeRaw, rehypeSanitize]}
      components={{
        a: ({ href, children }) => (
          <a href={href} target="_blank" rel="noopener noreferrer">{children}</a>
        ),
      }}
    >
      {message}
    </ReactMarkdown>
  );
}
