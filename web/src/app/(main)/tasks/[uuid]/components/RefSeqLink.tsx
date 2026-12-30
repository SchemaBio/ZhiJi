export function renderTranscript(value?: string) {
  if (!value || !/^[NX][MR]_\d+(?:\.\d+)?$/.test(value)) return value;
  return (
    <a
      href={`https://www.ncbi.nlm.nih.gov/nuccore/${value}`}
      target="_blank"
      rel="noopener noreferrer"
      className="text-accent-fg hover:underline"
      onClick={event => event.stopPropagation()}
    >
      {value}
    </a>
  );
}
