function triggerBlobDownload(filename: string, blob: Blob): void {
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  URL.revokeObjectURL(url);
}

export function downloadTextFile(filename: string, content: string, mimeType = 'text/csv;charset=utf-8'): void {
  triggerBlobDownload(filename, new Blob([content], { type: mimeType }));
}

export function downloadBuffer(
  filename: string,
  buffer: BlobPart,
  mimeType = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
): void {
  triggerBlobDownload(filename, new Blob([buffer], { type: mimeType }));
}
