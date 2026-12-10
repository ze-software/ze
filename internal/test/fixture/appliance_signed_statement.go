// Design: docs/architecture/appliance/builder.md -- end-to-end signed appliance image/binary statement and OpenSSH SSHSIG interop fixture.
// Related: selfupdate_signed.go, register_selfupdate_signed.go -- shared atomic file writer and fixture registration.

package fixture

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/updatesig"
)

const (
	applianceSubcommand         = "appliance"
	applianceSignedName         = "lab"
	applianceSignedKernelVer    = "6.12.9"
	applianceSignedSPDXVersion  = "SPDX-2.3"
	applianceSignedSBOMSuffix   = ".spdx.json"
	applianceSignedSSHPrincipal = "ze-test"
	applianceSignedTestVersion  = "26.49.31"
)

// runApplianceBuildSignedStatement proves AC-15, AC-22, and AC-25 through the
// real `ze appliance` CLI (`init`, `key show`, `sign image`, `sign binary`)
// and independent OpenSSH `ssh-keygen -Y verify` over both namespaces.
func runApplianceBuildSignedStatement(ctx context.Context, _ []string) error {
	zeBin, err := uiZEBinary()
	if err != nil {
		return err
	}
	sshKeygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		return fmt.Errorf("locate ssh-keygen for OpenSSH SSHSIG interop verification: %w", err)
	}

	relDir, err := os.MkdirTemp(".", "appliance-signed-stmt-")
	if err != nil {
		return err
	}
	dir, err := filepath.Abs(relDir)
	if err != nil {
		_ = os.RemoveAll(relDir)
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture-owned scratch tree

	appliancesDir := filepath.Join(dir, "appliances")
	if err := os.MkdirAll(appliancesDir, 0o750); err != nil {
		return err
	}

	cfgPath := filepath.Join(dir, "lab-config.json")
	cfgJSON := `{
  "identity": {"name": "lab", "hostname": "lab"},
  "credentials": {"username": "admin", "admin-enabled": true},
  "ssh": {"host": "0.0.0.0", "port": "22"},
  "web": {"enabled": true, "host": "0.0.0.0", "port": "8080"},
  "tls": {"cert-name": "lab", "validity-years": 10},
  "managed": false,
  "device": {"address": "192.0.2.10", "update-port": 443},
  "image": {"arch": "amd64", "size-bytes": 2147483648},
  "qemu": {"ssh-port": 2222, "web-port": 28080, "gokrazy-port": 18080}
}
`
	if err := writeFixtureFileAtomic(cfgPath, []byte(cfgJSON), 0o600); err != nil {
		return err
	}

	runAppliance := func(args ...string) (string, error) {
		full := append([]string{applianceSubcommand, "--dir", appliancesDir}, args...)
		cmd := exec.CommandContext(ctx, zeBin, full...) //nolint:gosec // fixture runs real ze appliance commands
		cmd.Env = extra1Environment(map[string]string{
			"ZE_APPLIANCE_SSH_PASSWORD": valueSecret,
			"ZE_APPLIANCE_PASSPHRASE":   "",
		})
		raw, runErr := cmd.CombinedOutput()
		return strings.TrimSpace(string(raw)), runErr
	}

	if out, err := runAppliance(argInit, "--config", cfgPath, applianceSignedName); err != nil {
		return fmt.Errorf("ze appliance init failed: %w\n%s", err, out)
	}

	keyOut, err := runAppliance("key", argShow, applianceSignedName)
	if err != nil {
		return fmt.Errorf("ze appliance key show failed: %w\n%s", err, keyOut)
	}
	_, keyLine, found := strings.Cut(strings.TrimSpace(keyOut), " ")
	if !found {
		return fmt.Errorf("unexpected key show output %q", keyOut)
	}
	imgPub, err := updatesig.ParsePublicKey(keyLine)
	if err != nil {
		return fmt.Errorf("parse appliance public key from key show: %w", err)
	}

	imgPath := filepath.Join(appliancesDir, applianceSignedName, "ze-test-26.12.02.img")
	diskBytes, err := buildMinimalSignedTestImage()
	if err != nil {
		return fmt.Errorf("build minimal GPT+FAT+SquashFS test image: %w", err)
	}
	if err := writeFixtureFileAtomic(imgPath, diskBytes, 0o600); err != nil {
		return err
	}

	if out, err := runAppliance("sign", fieldImage, applianceSignedName, imgPath, "version", applianceSignedTestVersion); err != nil {
		return fmt.Errorf("ze appliance sign image failed: %w\n%s", err, out)
	}

	imgStmtBytes, err := os.ReadFile(imgPath + selfUpdateStatementSuffix) //nolint:gosec // fixture-owned file
	if err != nil {
		return fmt.Errorf("read image statement: %w", err)
	}
	imgSigBytes, err := os.ReadFile(imgPath + selfUpdateSignatureSuffix) //nolint:gosec // fixture-owned file
	if err != nil {
		return fmt.Errorf("read image signature: %w", err)
	}
	sbomBytes, err := os.ReadFile(imgPath + applianceSignedSBOMSuffix) //nolint:gosec // fixture-owned file
	if err != nil {
		return fmt.Errorf("read image SBOM: %w", err)
	}

	verifiedImg, err := updatesig.VerifyImage(imgStmtBytes, imgSigBytes, []updatesig.PublicKey{imgPub})
	if err != nil {
		return fmt.Errorf("updatesig.VerifyImage: %w", err)
	}
	if verifiedImg.Statement.Appliance != applianceSignedName {
		return fmt.Errorf("image statement appliance = %q, want %q", verifiedImg.Statement.Appliance, applianceSignedName)
	}
	if verifiedImg.Statement.Version != applianceSignedTestVersion {
		return fmt.Errorf("image statement version = %q, want %s", verifiedImg.Statement.Version, applianceSignedTestVersion)
	}

	sbomSum := sha256.Sum256(sbomBytes)
	wantSBOMHex := hex.EncodeToString(sbomSum[:])
	if verifiedImg.Statement.SBOM.SHA256 != wantSBOMHex {
		return fmt.Errorf("statement sbom.sha256 = %q, want %q", verifiedImg.Statement.SBOM.SHA256, wantSBOMHex)
	}
	if err := verifySPDXSBOM(sbomBytes, applianceSignedKernelVer); err != nil {
		return err
	}

	imgAllowed := filepath.Join(dir, "image_allowed_signers")
	if err := writeFixtureFileAtomic(imgAllowed, []byte(applianceSignedSSHPrincipal+" "+imgPub.AuthorizedKey()+"\n"), 0o600); err != nil {
		return err
	}
	if err := runSSHKeygenVerify(ctx, sshKeygen, imgAllowed, updatesig.NamespaceImage, imgPath+selfUpdateSignatureSuffix, imgStmtBytes); err != nil {
		return fmt.Errorf("ssh-keygen -Y verify (image namespace) failed: %w", err)
	}
	if err := runSSHKeygenVerify(ctx, sshKeygen, imgAllowed, updatesig.NamespaceBinary, imgPath+selfUpdateSignatureSuffix, imgStmtBytes); err == nil {
		return errors.New("ssh-keygen -Y verify unexpectedly accepted image signature under binary namespace")
	}

	binPub, binPriv, err := updatesig.GenerateKey()
	if err != nil {
		return fmt.Errorf("generate binary signing key: %w", err)
	}
	binKeyPath := filepath.Join(dir, "binary_ecdsa_p384")
	if err := writeOpenSSHPrivateKey(binKeyPath, binPriv); err != nil {
		return err
	}
	sampleBin := filepath.Join(dir, "sample-ze")
	if err := writeFixtureFileAtomic(sampleBin, []byte("ze-sample-binary-for-openssh-sshsig-check\n"), 0o755); err != nil {
		return err
	}
	if out, err := runAppliance("sign", "binary", sampleBin, "version", applianceSignedTestVersion, "key", binKeyPath); err != nil {
		return fmt.Errorf("ze appliance sign binary failed: %w\n%s", err, out)
	}

	binStmtBytes, err := os.ReadFile(sampleBin + selfUpdateStatementSuffix) //nolint:gosec // fixture-owned file
	if err != nil {
		return fmt.Errorf("read binary statement: %w", err)
	}
	binSigBytes, err := os.ReadFile(sampleBin + selfUpdateSignatureSuffix) //nolint:gosec // fixture-owned file
	if err != nil {
		return fmt.Errorf("read binary signature: %w", err)
	}
	if _, err := updatesig.VerifyBinary(binStmtBytes, binSigBytes, []updatesig.PublicKey{binPub}); err != nil {
		return fmt.Errorf("updatesig.VerifyBinary: %w", err)
	}

	binAllowed := filepath.Join(dir, "binary_allowed_signers")
	if err := writeFixtureFileAtomic(binAllowed, []byte(applianceSignedSSHPrincipal+" "+binPub.AuthorizedKey()+"\n"), 0o600); err != nil {
		return err
	}
	if err := runSSHKeygenVerify(ctx, sshKeygen, binAllowed, updatesig.NamespaceBinary, sampleBin+selfUpdateSignatureSuffix, binStmtBytes); err != nil {
		return fmt.Errorf("ssh-keygen -Y verify (binary namespace) failed: %w", err)
	}
	if err := runSSHKeygenVerify(ctx, sshKeygen, binAllowed, updatesig.NamespaceImage, sampleBin+selfUpdateSignatureSuffix, binStmtBytes); err == nil {
		return errors.New("ssh-keygen -Y verify unexpectedly accepted binary signature under image namespace")
	}

	var tb textbuf.Buffer
	return tb.Str("OK: signed image and binary statements verified by ssh-keygen -Y verify (").
		Str(applianceSignedSPDXVersion).Str(", sbom=").Str(wantSBOMHex[:12]).Str(")\n").StdErr()
}

func runSSHKeygenVerify(ctx context.Context, sshKeygen, allowedPath, namespace, sigPath string, payload []byte) error {
	cmd := exec.CommandContext(ctx, sshKeygen, "-Y", "verify", "-f", allowedPath, "-I", applianceSignedSSHPrincipal, "-n", namespace, "-s", sigPath) //nolint:gosec // fixture invokes OpenSSH ssh-keygen
	cmd.Stdin = bytes.NewReader(payload)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func verifySPDXSBOM(raw []byte, wantKernelVersion string) error {
	var doc struct {
		SPDXVersion string `json:"spdxVersion"`
		DataLicense string `json:"dataLicense"`
		SPDXID      string `json:"SPDXID"`
		Packages    []struct {
			Name        string `json:"name"`
			VersionInfo string `json:"versionInfo"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("unmarshal SPDX SBOM JSON: %w", err)
	}
	if doc.SPDXVersion != applianceSignedSPDXVersion {
		return fmt.Errorf("spdxVersion = %q, want %s", doc.SPDXVersion, applianceSignedSPDXVersion)
	}
	if doc.DataLicense != "CC0-1.0" {
		return fmt.Errorf("dataLicense = %q, want CC0-1.0", doc.DataLicense)
	}
	if doc.SPDXID != "SPDXRef-DOCUMENT" {
		return fmt.Errorf("SPDXID = %q, want SPDXRef-DOCUMENT", doc.SPDXID)
	}
	for _, pkg := range doc.Packages {
		if pkg.Name == "linux-kernel" {
			if pkg.VersionInfo != wantKernelVersion {
				return fmt.Errorf("linux-kernel versionInfo = %q, want %q", pkg.VersionInfo, wantKernelVersion)
			}
			return nil
		}
	}
	return errors.New("SPDX SBOM missing linux-kernel package")
}

// buildMinimalSignedTestImage constructs a minimal four-partition GPT disk
// image with a valid FAT16 boot sector and a valid SquashFS v4 root containing
// /etc/linux-gpl-notice so `ze appliance sign image` parses both partitions and
// kernel provenance without requiring external image builders.
func buildMinimalSignedTestImage() ([]byte, error) {
	sqRoot, err := buildFixtureSquashFS(map[string]map[string][]byte{
		"etc": {
			"linux-gpl-notice": []byte("Linux " + applianceSignedKernelVer + " (Ze runtime kernel)\nLicensed under GPLv2\n"),
		},
	})
	if err != nil {
		return nil, err
	}

	const (
		sectorSize  = 512
		bootSectors = 8
		permSectors = 8
		headerEnd   = 34
		trailerLen  = 34
	)
	rootSectors := max(8, (len(sqRoot)+sectorSize-1)/sectorSize)
	totalSectors := headerEnd + bootSectors + rootSectors + rootSectors + permSectors + trailerLen
	disk := make([]byte, totalSectors*sectorSize)

	for i := range 440 {
		disk[i] = 0xa5
	}
	copy(disk[440:446], "diskid")
	disk[462+4] = 0xee
	binary.LittleEndian.PutUint32(disk[462+8:], 1)
	disk[510], disk[511] = 0x55, 0xaa

	header := disk[sectorSize : 2*sectorSize]
	copy(header, "EFI PART")
	binary.LittleEndian.PutUint32(header[8:], 0x10000)
	binary.LittleEndian.PutUint32(header[12:], 92)
	binary.LittleEndian.PutUint64(header[24:], 1)
	binary.LittleEndian.PutUint64(header[32:], uint64(totalSectors-1))
	binary.LittleEndian.PutUint64(header[40:], headerEnd)
	binary.LittleEndian.PutUint64(header[48:], uint64(totalSectors-trailerLen))
	binary.LittleEndian.PutUint64(header[72:], 2)
	binary.LittleEndian.PutUint32(header[80:], 4)
	binary.LittleEndian.PutUint32(header[84:], 128)

	bootStart := headerEnd
	rootAStart := bootStart + bootSectors
	rootBStart := rootAStart + rootSectors
	permStart := rootBStart + rootSectors
	partBounds := [4][2]int{
		{bootStart, bootStart + bootSectors - 1},
		{rootAStart, rootAStart + rootSectors - 1},
		{rootBStart, rootBStart + rootSectors - 1},
		{permStart, permStart + permSectors - 1},
	}
	for i := range 4 {
		entry := disk[1024+i*128 : 1024+(i+1)*128]
		entry[0], entry[16] = byte(i+1), byte(i+10)
		binary.LittleEndian.PutUint64(entry[32:], uint64(partBounds[i][0]))
		binary.LittleEndian.PutUint64(entry[40:], uint64(partBounds[i][1]))
	}
	binary.LittleEndian.PutUint32(header[88:], crc32.ChecksumIEEE(disk[1024:1536]))
	binary.LittleEndian.PutUint32(header[16:], crc32.ChecksumIEEE(header[:92]))

	boot := disk[bootStart*sectorSize : (bootStart+bootSectors)*sectorSize]
	boot[0] = 0xeb
	binary.LittleEndian.PutUint16(boot[11:], sectorSize)
	binary.LittleEndian.PutUint16(boot[19:], bootSectors)
	copy(boot[54:], "FAT16   ")
	boot[510], boot[511] = 0x55, 0xaa
	copy(boot[sectorSize:], "ze fixture kernel and boot config")

	copy(disk[rootAStart*sectorSize:], sqRoot)
	copy(disk[permStart*sectorSize:], "PERSISTENT CONFIG")
	return disk, nil
}

// buildFixtureSquashFS builds a minimal SquashFS v4 root image matching
// gokrazy's layout (zlib data blocks and uncompressed metadata blocks).
func buildFixtureSquashFS(dirs map[string]map[string][]byte) ([]byte, error) {
	const (
		sqMagic       = 0x73717368
		sqHeaderBytes = 96
		sqBlockSize   = 131072
		sqCompZlib    = 1
		sqDirType     = 1
		sqFileType    = 2
		sqMetaUncomp  = 0x8000
		sqBlockUncomp = 1 << 24
	)

	var out bytes.Buffer
	out.Write(make([]byte, sqHeaderBytes))

	var inodeBuf bytes.Buffer
	var dirBuf bytes.Buffer
	var nextInode uint32 = 1

	type sqEntry struct {
		name      string
		entryType uint16
		inodeOff  uint16
		inodeNum  uint32
	}

	writeDirEntries := func(entries []sqEntry) {
		if len(entries) == 0 {
			return
		}
		_ = binary.Write(&dirBuf, binary.LittleEndian, struct {
			Count       uint32
			StartBlock  uint32
			InodeOffset uint32
		}{
			Count:       uint32(len(entries) - 1),
			StartBlock:  0,
			InodeOffset: entries[0].inodeNum,
		})
		for _, e := range entries {
			_ = binary.Write(&dirBuf, binary.LittleEndian, struct {
				Offset      uint16
				InodeNumber int16
				EntryType   uint16
				Size        uint16
			}{
				Offset:      e.inodeOff,
				InodeNumber: int16(e.inodeNum - entries[0].inodeNum),
				EntryType:   e.entryType,
				Size:        uint16(len(e.name) - 1),
			})
			dirBuf.WriteString(e.name)
		}
	}

	var rootEntries []sqEntry
	for dirName, files := range dirs {
		var subEntries []sqEntry
		for fileName, content := range files {
			fileStart := uint32(out.Len())
			var blockSizes []uint32
			for off := 0; off < len(content); off += sqBlockSize {
				chunk := content[off:min(off+sqBlockSize, len(content))]
				var comp bytes.Buffer
				zw := zlib.NewWriter(&comp)
				if _, err := zw.Write(chunk); err != nil {
					return nil, err
				}
				if err := zw.Close(); err != nil {
					return nil, err
				}
				if comp.Len() < len(chunk) {
					out.Write(comp.Bytes())
					blockSizes = append(blockSizes, uint32(comp.Len()))
				} else {
					out.Write(chunk)
					blockSizes = append(blockSizes, uint32(len(chunk))|sqBlockUncomp)
				}
			}

			inodeOff := uint16(inodeBuf.Len())
			inodeNum := nextInode
			nextInode++
			_ = binary.Write(&inodeBuf, binary.LittleEndian, struct {
				InodeType   uint16
				Mode        uint16
				Uid         uint16
				Gid         uint16
				Mtime       int32
				InodeNumber uint32
				StartBlock  uint32
				Fragment    uint32
				Offset      uint32
				FileSize    uint32
			}{
				InodeType:   sqFileType,
				Mode:        0o555,
				InodeNumber: inodeNum,
				StartBlock:  fileStart,
				Fragment:    0xFFFFFFFF,
				FileSize:    uint32(len(content)),
			})
			_ = binary.Write(&inodeBuf, binary.LittleEndian, blockSizes)

			subEntries = append(subEntries, sqEntry{
				name:      fileName,
				entryType: sqFileType,
				inodeOff:  inodeOff,
				inodeNum:  inodeNum,
			})
		}

		dirOff := dirBuf.Len()
		writeDirEntries(subEntries)
		dirLen := dirBuf.Len() - dirOff

		subInodeOff := uint16(inodeBuf.Len())
		subInodeNum := nextInode
		nextInode++
		_ = binary.Write(&inodeBuf, binary.LittleEndian, struct {
			InodeType   uint16
			Mode        uint16
			Uid         uint16
			Gid         uint16
			Mtime       int32
			InodeNumber uint32
			StartBlock  uint32
			Nlink       uint32
			FileSize    uint16
			Offset      uint16
			ParentInode uint32
		}{
			InodeType:   sqDirType,
			Mode:        0o555,
			InodeNumber: subInodeNum,
			StartBlock:  0,
			Nlink:       2,
			FileSize:    uint16(dirLen + 3),
			Offset:      uint16(dirOff),
		})
		rootEntries = append(rootEntries, sqEntry{
			name:      dirName,
			entryType: sqDirType,
			inodeOff:  subInodeOff,
			inodeNum:  subInodeNum,
		})
	}

	rootDirOff := dirBuf.Len()
	writeDirEntries(rootEntries)
	rootDirLen := dirBuf.Len() - rootDirOff

	rootInodeOff := uint16(inodeBuf.Len())
	rootInodeNum := nextInode
	_ = binary.Write(&inodeBuf, binary.LittleEndian, struct {
		InodeType   uint16
		Mode        uint16
		Uid         uint16
		Gid         uint16
		Mtime       int32
		InodeNumber uint32
		StartBlock  uint32
		Nlink       uint32
		FileSize    uint16
		Offset      uint16
		ParentInode uint32
	}{
		InodeType:   sqDirType,
		Mode:        0o555,
		InodeNumber: rootInodeNum,
		StartBlock:  0,
		Nlink:       2,
		FileSize:    uint16(rootDirLen + 3),
		Offset:      uint16(rootDirOff),
	})

	inodeTableStart := int64(out.Len())
	_ = binary.Write(&out, binary.LittleEndian, uint16(inodeBuf.Len())|sqMetaUncomp)
	out.Write(inodeBuf.Bytes())

	dirTableStart := int64(out.Len())
	_ = binary.Write(&out, binary.LittleEndian, uint16(dirBuf.Len())|sqMetaUncomp)
	out.Write(dirBuf.Bytes())

	bytesUsed := int64(out.Len())
	img := out.Bytes()
	binary.LittleEndian.PutUint32(img[0:4], sqMagic)
	binary.LittleEndian.PutUint32(img[4:8], rootInodeNum)
	binary.LittleEndian.PutUint32(img[12:16], sqBlockSize)
	binary.LittleEndian.PutUint16(img[20:22], sqCompZlib)
	binary.LittleEndian.PutUint16(img[28:30], 4)
	binary.LittleEndian.PutUint64(img[32:40], uint64(rootInodeOff))
	binary.LittleEndian.PutUint64(img[40:48], uint64(bytesUsed))
	binary.LittleEndian.PutUint64(img[64:72], uint64(inodeTableStart))
	binary.LittleEndian.PutUint64(img[72:80], uint64(dirTableStart))
	return img, nil
}
