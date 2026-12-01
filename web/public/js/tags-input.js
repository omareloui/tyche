// tagsInput edits a comma separated list as chips (see form.TagsInput). The
// hidden input keeps the list joined by ", " for the form to submit; Enter,
// comma or leaving the field adds the draft, Backspace on an empty draft
// removes the last chip. With list (form.TagsInputList) the hidden input
// holds a JSON array instead and a comma stays in the entry.
document.addEventListener("alpine:init", () => {
  Alpine.data("tagsInput", (list = false) => ({
    tags: [],
    draft: "",

    get value() {
      return list ? JSON.stringify(this.tags) : this.tags.join(", ");
    },

    init() {
      const raw = this.$refs.input.value;
      let tags = null;
      if (list && raw.trim().startsWith("[")) {
        try {
          tags = JSON.parse(raw);
        } catch {}
      }
      this.tags = (Array.isArray(tags) ? tags.map(String) : raw.split(","))
        .map((t) => t.trim())
        .filter(Boolean);
    },

    add() {
      for (const part of list ? [this.draft] : this.draft.split(",")) {
        const tag = part.trim();
        const exists = this.tags.some(
          (t) => t.toLowerCase() === tag.toLowerCase(),
        );
        if (tag && !exists) this.tags.push(tag);
      }
      this.draft = "";
    },

    has(tag) {
      return this.tags.some((t) => t.toLowerCase() === tag.toLowerCase());
    },

    // pick adds a suggestion.
    pick(tag) {
      if (!this.has(tag)) this.tags.push(tag);
    },

    remove(i) {
      this.tags.splice(i, 1);
      this.$refs.draft.focus();
    },

    backspace() {
      if (this.draft === "") this.tags.pop();
    },
  }));
});
