# The stand-ins for the models: which prepared answer a prompt gets, as one JSON string.
# Read by bin/claude and bin/pi.

answer() {
  case "$1" in
    *"Two tasks. First, judge the text with every change"*) name=after ;;
    *"This is a check of how well you know the owner."*) name=prediction ;;
    *"Propose changes to the text."*"You judge a text against decisions"*) name=judge-proposals ;;
    *"Propose changes to the text."*) name=proposals ;;
    *"Judge the text against every case."*) name=before ;;
    *) echo "the stand-in has no answer to this" >&2; exit 1 ;;
  esac
  sleep "${STANDIN_SECONDS:-0}"
  sed 's/[\\"]/\\&/g' "$here/answers/$name.json" | tr '\n' ' '
}
