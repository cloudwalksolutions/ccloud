package cmd_test

import (
	"bytes"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/cloudwalksolutions/ccloud/cmd"
)

var _ = Describe("ccloud skills install", func() {
	var (
		skills    string
		out, errs *bytes.Buffer
	)

	BeforeEach(func() {
		home := GinkgoT().TempDir()
		GinkgoT().Setenv("HOME", home)
		skills = filepath.Join(home, ".claude", "skills")
		out, errs = &bytes.Buffer{}, &bytes.Buffer{}
	})

	install := func() error {
		return cmd.Run([]string{"skills", "install"}, out, errs, example, "dev")
	}

	It("gives your coding agent ccloud's skills and the hook that guards them, naming each skill", func() {
		Expect(install()).To(Succeed())

		for _, skill := range []string{"ccloud-diagnose", "ccloud-ci-failure", "ccloud-feature-env", "ccloud-prove-live"} {
			Expect(filepath.Join(skills, skill, "SKILL.md")).To(BeAnExistingFile())
			Expect(out.String()).To(ContainSubstring(filepath.Join(skills, skill) + "\n"))
		}
		Expect(filepath.Join(skills, "ccloud-guard", "guard.sh")).To(BeAnExistingFile())
	})

	It("replaces an older copy whole, so a file the new release dropped does not linger", func() {
		dropped := filepath.Join(skills, "ccloud-diagnose", "dropped.md")
		Expect(os.MkdirAll(filepath.Dir(dropped), 0o700)).To(Succeed())
		Expect(os.WriteFile(dropped, nil, 0o600)).To(Succeed())

		Expect(install()).To(Succeed())

		Expect(dropped).NotTo(BeAnExistingFile())
		Expect(filepath.Join(skills, "ccloud-diagnose", "SKILL.md")).To(BeAnExistingFile())
	})

	It("says why when it cannot write your skills directory", func() {
		Expect(os.MkdirAll(filepath.Dir(skills), 0o700)).To(Succeed())
		Expect(os.Mkdir(skills, 0o500)).To(Succeed())

		Expect(install()).To(MatchError(ContainSubstring(skills)))
	})

	It("says why when it cannot tell where your home directory is", func() {
		GinkgoT().Setenv("HOME", "")

		Expect(install()).To(MatchError(ContainSubstring("$HOME")))
	})
})
