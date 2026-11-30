# Fail the plan while the organization does not require a second factor.
data "livck_security_policy" "current" {
  lifecycle {
    postcondition {
      condition     = self.mfa_level != "none"
      error_message = "The organization does not require a second factor for sign-in."
    }
  }
}

output "members_without_required_factor" {
  value = data.livck_security_policy.current.members_noncompliant
}
