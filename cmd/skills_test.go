package cmd_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/cloudwalksolutions/ccloud/cmd"
)

var _ = Describe("ccloud's skills", func() {
	It("tell an agent only commands and flags ccloud has", func() {
		pages, err := filepath.Glob("../internal/skills/files/*/SKILL.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(pages).NotTo(BeEmpty())
		command := regexp.MustCompile("(?m)(?:`|^)ccloud ([^`|\n]*)")
		for _, page := range pages {
			text, err := os.ReadFile(page)
			Expect(err).NotTo(HaveOccurred())
			for _, line := range command.FindAllStringSubmatch(string(text), -1) {
				args := append(strings.Fields(line[1]), "--help")
				Expect(cmd.Run(args, &bytes.Buffer{}, &bytes.Buffer{}, example, "dev")).To(Succeed(), "%s: ccloud %s", page, line[1])
			}
		}
	})
})

var _ = Describe("ccloud skills install", func() {
	var (
		home, skills string
		out, errs    *bytes.Buffer
	)

	BeforeEach(func() {
		home = GinkgoT().TempDir()
		GinkgoT().Setenv("HOME", home)
		Expect(os.Mkdir(filepath.Join(home, ".claude"), 0o700)).To(Succeed())
		skills = filepath.Join(home, ".claude", "skills")
		out, errs = &bytes.Buffer{}, &bytes.Buffer{}
	})

	install := func() error {
		return cmd.Run([]string{"skills", "install"}, out, errs, example, "dev")
	}

	It("says which coding agents it looks for when it finds none", func() {
		Expect(os.Remove(filepath.Join(home, ".claude"))).To(Succeed())

		Expect(install()).To(MatchError(SatisfyAll(ContainSubstring("~/.claude"), ContainSubstring("~/.pi"))))
		Expect(filepath.Join(home, ".claude")).NotTo(BeADirectory())
	})

	It("gives pi the skills in the Agent Skills directory, and leaves Claude Code alone when it is not installed", func() {
		Expect(os.Remove(filepath.Join(home, ".claude"))).To(Succeed())
		Expect(os.Mkdir(filepath.Join(home, ".pi"), 0o700)).To(Succeed())

		Expect(install()).To(Succeed())

		shared := filepath.Join(home, ".agents", "skills", "ccloud-diagnose")
		Expect(filepath.Join(shared, "SKILL.md")).To(BeAnExistingFile())
		Expect(out.String()).To(ContainSubstring(shared + "\n"))
		Expect(filepath.Join(home, ".claude")).NotTo(BeADirectory())
	})

	It("gives Claude Code ccloud's skills, naming each one and nothing else", func() {
		Expect(install()).To(Succeed())

		named := ""
		for _, skill := range []string{"ccloud-ci-failure", "ccloud-diagnose", "ccloud-feature-env", "ccloud-prove-live"} {
			Expect(filepath.Join(skills, skill, "SKILL.md")).To(BeAnExistingFile())
			named += filepath.Join(skills, skill) + "\n"
		}
		Expect(out.String()).To(Equal(named))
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
