package core

// What the server accepts as a name, for a client that says so while it is typed.

func ValidMachineName(s string) bool { return machineName.MatchString(s) }
func ValidUserName(s string) bool    { return userName.MatchString(s) }
func ValidHomeName(s string) bool    { return homeConfigName.MatchString(s) }
func ValidModuleName(s string) bool  { return moduleName.MatchString(s) }
func ValidSecretName(s string) bool  { return secretName.MatchString(s) }
func ValidPackageAttr(s string) bool { return packageAttr.MatchString(s) }
func ValidInputName(s string) bool   { return inputName.MatchString(s) }
func ValidDNSName(s string) bool     { return dnsName.MatchString(s) }

// PlainAttr says whether Nix takes an attribute's name without quotes.
func PlainAttr(s string) bool { return plainAttr.MatchString(s) }
