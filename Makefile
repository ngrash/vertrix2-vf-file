PROGRAM = vertrix2-vf-file

$(PROGRAM): main.go
	go build -o $(PROGRAM) $^

TEST_INSTALLER_FILE = test/Vertrix2-v2.0-Install.exe
TEST_INSTALLER_URL = https://vertrixgame.com/downloads/files-download/14_8860ad08124d013d08ea2ebd3749ea61
TEST_DATA_FILE = test/Vertrix2.vf

$(TEST_INSTALLER_FILE):
	mkdir -p test && cd test && wget --content-disposition $(TEST_INSTALLER_URL)

$(TEST_DATA_FILE): $(TEST_INSTALLER_FILE)
	cd test && unace -y x ../$<
	touch $@

test: $(TEST_DATA_FILE) $(PROGRAM)
	@echo Extracting archive
	./$(PROGRAM) -overwrite -extract -data-dir test/assets -archive-file $< 
	@echo Creating clone                    
	./$(PROGRAM) -overwrite -create  -data-dir test/assets -archive-file test/Vertrix2.vf-clone 
	@echo Extracting clone
	./$(PROGRAM) -overwrite -extract -data-dir test/assets-clone    -archive-file test/Vertrix2.vf-clone
	@echo "Showing difference (no difference is good)"
	diff -r test/assets test/assets-clone
.PHONY: test

inspect: test/$(DATA_FILE)
	hexyl test/$(DATA_FILE) | less -r
.PHONY: inspect