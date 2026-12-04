export function reviewerNames(input: string) {
  return [...new Set(input.split(/[\s,]+/).filter(Boolean).map(name => name.replace(/^@/, '')))];
}

export function validPilotSelection(ci: boolean, comments: boolean, names: string[]) {
  return (ci || comments || names.length > 0) &&
    names.every(name => /^[a-z0-9][a-z0-9-]*(?:\/[a-z0-9][a-z0-9_-]*)?$/i.test(name));
}
