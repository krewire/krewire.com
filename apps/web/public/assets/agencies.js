(function () {
  function showFeedback(el, message, isError) {
    if (!el) return;
    el.textContent = message;
    el.className = isError
      ? "rounded-md p-3 text-sm font-semibold border border-danger text-danger bg-subtle"
      : "rounded-md p-3 text-sm font-semibold border border-primary text-fg bg-subtle";
  }

  function selectPartner(name) {
    var select = document.querySelector('select[name="partner_preference"]');
    if (select && name) {
      select.value = name;
    }
  }

  function submitForm(form, feedbackEl, endpoint, successMessage) {
    var submitBtn = form.querySelector('button[type="submit"]');
    var defaultLabel = submitBtn ? submitBtn.textContent : "";
    var data = {};
    var fd = new FormData(form);
    fd.forEach(function (val, key) {
      data[key] = typeof val === "string" ? val.trim() : val;
    });

    if (submitBtn) {
      submitBtn.disabled = true;
      submitBtn.textContent = "Submitting...";
    }
    showFeedback(feedbackEl, "Sending your submission...", false);

    fetch(endpoint, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "Accept": "application/json"
      },
      body: JSON.stringify(data)
    })
      .then(function (res) {
        return res.json().catch(function () { return {}; }).then(function (body) {
          if (!res.ok) {
            throw new Error(body.error || "Unable to submit right now. Please try again.");
          }
          return body;
        });
      })
      .then(function () {
        form.reset();
        showFeedback(feedbackEl, successMessage, false);
      })
      .catch(function (err) {
        showFeedback(feedbackEl, err.message || "Unable to submit right now. Please try again.", true);
      })
      .finally(function () {
        if (submitBtn) {
          submitBtn.disabled = false;
          submitBtn.textContent = defaultLabel;
        }
      });
  }

  document.addEventListener("DOMContentLoaded", function () {
    document.querySelectorAll("[data-select-partner]").forEach(function (btn) {
      btn.addEventListener("click", function () {
        selectPartner(btn.getAttribute("data-select-partner"));
      });
    });

    var reqForm = document.querySelector("[data-service-request-form]");
    var reqFeedback = document.querySelector("[data-service-feedback]");
    if (reqForm) {
      reqForm.addEventListener("submit", function (e) {
        e.preventDefault();
        submitForm(
          reqForm,
          reqFeedback,
          "/api/agencies/requests",
          "Service request received! Our team will review your brief and follow up by email."
        );
      });
    }

    var applyForm = document.querySelector("[data-partner-apply-form]");
    var applyFeedback = document.querySelector("[data-partner-feedback]");
    if (applyForm) {
      applyForm.addEventListener("submit", function (e) {
        e.preventDefault();
        submitForm(
          applyForm,
          applyFeedback,
          "/api/agencies/partners/apply",
          "Application received! We will review your studio details and contact you soon."
        );
      });
    }
  });
})();
