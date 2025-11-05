package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

var (
	createFlag      = flag.Bool("create", false, "Create an archive-file from a data-dir")
	extractFlag     = flag.Bool("extract", false, "Extract an archive-file into a data-dir")
	dataDirFlag     = flag.String("data-dir", "vertrix2-data", "")
	archiveFileFlag = flag.String("archive-file", "Vertrix2.vf", "")
	overwriteFlag   = flag.Bool("overwrite", false, "Overwrite existing archive file or data dir")
)

func run() error {
	flag.Parse()

	if *createFlag == *extractFlag {
		fmt.Fprintln(flag.CommandLine.Output(), "expected either -create or -extract")
		flag.Usage()
		os.Exit(1)
	}

	switch {
	case *createFlag:
		return createCommand()
	case *extractFlag:
		return extractCommand()
	default:
		panic("impossible!")
	}
}

const magicFirstByte = 0x0a

type Header struct {
	Magic      uint32
	NumRecords uint32
}

type Record struct {
	DataSize uint32
	DataAddr uint32
	NameLen  uint32
	Name     []byte
}

func recordNameToPath(name []byte) string {
	s := strings.TrimLeft(string(name), ".\\")
	parts := strings.Split(s, "\\")
	return filepath.Join(parts...)
}

func recordNameFromPath(path string) []byte {
	parts := strings.Split(path, "/")
	s := strings.Join(parts, "\\")
	return []byte(".\\" + s)
}

func extractCommand() error {
	info, err := os.Stat(*dataDirFlag)
	if os.IsNotExist(err) {
		// good!
	} else if err != nil {
		return fmt.Errorf("stat data dir: %w", err)
	} else { // exists
		if !info.IsDir() {
			fmt.Fprintln(flag.CommandLine.Output(), "data-dir is an existing file. Will not overwrite it.")
			os.Exit(1)
		}
		if !*overwriteFlag {
			fmt.Fprintln(flag.CommandLine.Output(), "data-dir already exists. Use -overwrite to overwrite it.")
			os.Exit(1)
		}
	}

	f, err := os.Open(*archiveFileFlag)
	if err != nil {
		return fmt.Errorf("open source file %s: %w", *archiveFileFlag, err)
	}
	defer f.Close()

	var hdr Header
	if err := binary.Read(f, binary.LittleEndian, &hdr); err != nil {
		return fmt.Errorf("read header: %w", err)
	}

	idx := make([]Record, hdr.NumRecords)
	var lastAddr uint32

	for i := range idx {
		if err := binary.Read(f, binary.LittleEndian, &idx[i].DataSize); err != nil {
			return fmt.Errorf("read data size: %w", err)
		}

		if err := binary.Read(f, binary.LittleEndian, &idx[i].DataAddr); err != nil {
			return fmt.Errorf("read data addr: %w", err)
		}

		if err := binary.Read(f, binary.LittleEndian, &idx[i].NameLen); err != nil {
			return fmt.Errorf("read name length: %w", err)
		}

		idx[i].Name = make([]byte, idx[i].NameLen)
		if _, err := io.ReadFull(f, idx[i].Name); err != nil {
			return fmt.Errorf("read name: %w", err)
		}

		if idx[i].DataAddr > lastAddr {
			lastAddr = idx[i].DataAddr
		} else {
			fmt.Println("assertion failed: expected monotonous increase in data addr")
			break
		}
	}

	tr := tabwriter.NewWriter(os.Stdout, 0, 0, 1, ' ', tabwriter.Debug)
	fmt.Fprintf(tr, "name (len)\t data size\t data addr (dec)\n")
	for _, r := range idx {
		fmt.Fprintf(tr, "%s (%d)\t %d B\t %#08x (%d)\n",
			r.Name, r.NameLen,
			r.DataSize,
			r.DataAddr, r.DataAddr,
		)
	}
	tr.Flush()

	if err := os.RemoveAll(*dataDirFlag); err != nil {
		return fmt.Errorf("clear data dir: %w", err)
	}
	if err := os.MkdirAll(*dataDirFlag, os.ModePerm); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	out, err := os.OpenRoot(*dataDirFlag)
	if err != nil {
		return fmt.Errorf("open output dir: %w", err)
	}
	defer out.Close()

	for _, r := range idx {
		data := make([]byte, r.DataSize)
		if _, err := io.ReadFull(f, data); err != nil {
			return fmt.Errorf("read %+v: %w", r, err)
		}
		dst := recordNameToPath(r.Name)
		dir := filepath.Dir(dst)
		out.MkdirAll(dir, fs.ModePerm)
		if err := out.WriteFile(dst, data, fs.ModePerm); err != nil {
			return fmt.Errorf("write %+v: %w", r, err)
		}
	}

	pos, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return fmt.Errorf("seek current position: %w", err)
	}

	info, err = f.Stat()
	if err != nil {
		return fmt.Errorf("stat archive file: %w", err)
	}
	rest := info.Size() - pos
	if rest != 0 {
		return fmt.Errorf("file not fully consumed: %d bytes remain", rest)
	}

	return nil
}

type inputFile struct {
	filePath   string
	recordName []byte
}

func createCommand() error {
	info, err := os.Stat(*archiveFileFlag)
	if os.IsNotExist(err) {
		// good!
	} else if err != nil {
		return fmt.Errorf("stat archive file: %w", err)
	} else { // exists
		if info.IsDir() {
			fmt.Fprintln(flag.CommandLine.Output(), "archive-file is an existing directory. Will not overwrite it.")
			os.Exit(1)
		}
		if !*overwriteFlag {
			fmt.Fprintln(flag.CommandLine.Output(), "archive-file already exists. Use -overwrite to overwrite it.")
			os.Exit(1)
		}
	}

	var inputFiles []inputFile
	var idxSize int
	var dataSize int

	err = filepath.Walk(*dataDirFlag, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return fmt.Errorf("walking path %q: %w", path, err)
		}
		if info.IsDir() {
			return nil // Skip dirs; we only care for files.
		}
		rel, err := filepath.Rel(*dataDirFlag, path)
		if err != nil {
			return fmt.Errorf("get relative path: %w", err)
		}
		recordName := recordNameFromPath(rel)
		recordSize := 3*4 + len(recordName) // three uint32 + variable name
		idxSize += recordSize
		dataSize += int(info.Size())
		inputFiles = append(inputFiles, inputFile{
			filePath:   path,
			recordName: recordName,
		})
		return nil
	})
	if err != nil {
		return fmt.Errorf("walk input dir: %w", err)
	}

	// Make one shared buffer and two writers that write
	// to the non-overlapping index and data sections.
	hdrSize := 2 * 4 // two uint32
	buf := make([]byte, hdrSize+idxSize+dataSize)
	idx := bytes.NewBuffer(buf[:hdrSize+idxSize])
	idx.Reset()
	dataAddr := hdrSize + idxSize
	data := bytes.NewBuffer(buf[dataAddr:])
	data.Reset()

	binary.Write(idx, binary.LittleEndian, Header{
		Magic:      magicFirstByte,
		NumRecords: uint32(len(inputFiles)),
	})

	for _, in := range inputFiles {
		f, err := os.Open(in.filePath)
		if err != nil {
			return fmt.Errorf("open input file %q: %w", in.filePath, err)
		}

		size, err := io.Copy(data, f)
		f.Close()
		if err != nil {
			return fmt.Errorf("copy input file to data buffer: %w", err)
		}

		if err := binary.Write(idx, binary.LittleEndian, uint32(size)); err != nil {
			return fmt.Errorf("write record data size: %w", err)
		}
		if err := binary.Write(idx, binary.LittleEndian, uint32(dataAddr)); err != nil {
			return fmt.Errorf("write record data addr: %w", err)
		}
		if err := binary.Write(idx, binary.LittleEndian, uint32(len(in.recordName))); err != nil {
			return fmt.Errorf("write record name length: %w", err)
		}
		if _, err := idx.Write(in.recordName); err != nil {
			return fmt.Errorf("write record name: %w", err)
		}

		dataAddr += int(size)
	}

	if err := os.WriteFile(*archiveFileFlag, buf, fs.ModePerm); err != nil {
		return fmt.Errorf("write output file %s: %w", *archiveFileFlag, err)
	}

	return nil
}
