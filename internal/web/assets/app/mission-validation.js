// Directory existence and CLI safety remain authoritative on the hub.
export function missionInputError({ model, effort, cwd }, profile) {
  if (model && profile?.allowed_models?.length && !profile.allowed_models.includes(model)) {
    return 'Choose a model supported by the selected agent or clear it to use the default.';
  }
  if (effort && profile?.allowed_efforts?.length && !profile.allowed_efforts.includes(effort)) {
    return 'Choose an effort supported by the selected agent.';
  }
  if (cwd && cwd !== '~' && !cwd.startsWith('~/') && !cwd.startsWith('/') && !/^(?:[A-Za-z]:[\\/]|\\\\)/.test(cwd)) {
    return 'Use an absolute working directory, ~/path, or leave it blank.';
  }
  return '';
}
