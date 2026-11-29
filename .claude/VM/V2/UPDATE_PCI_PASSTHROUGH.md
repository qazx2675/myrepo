# 기존 설치 서버에 변경분 반영하기

예전의 `bin_os8/`·`bin_os6/` 압축 파일과 빌드 스크립트는 없어졌습니다. 실행파일이 소스 폴더에 그대로 들어 있으므로, 바뀐 파일을 같은 경로에 덮어쓰면 됩니다.

1. 기존 폴더를 백업합니다.
2. 새 V2 에서 바뀐 실행파일과 스크립트를 같은 경로로 복사합니다. 사용자 파일(`SPEC_DIR/`, `vcenter.txt`, `secret/`, `VMsetup/*.txt`)은 덮어쓰지 않습니다.
3. 실행 권한을 확인합니다(`chmod +x`).
4. `./vm_setup.sh -u <user> -n` 으로 계획이 정상 출력되는지 확인합니다.

PCI 패스스루의 스펙 키와 동작은 [VMsetup/README.md](VMsetup/README.md) 와 [pci_passthrough-source/README.md](VMsetup/pci_passthrough-source/README.md) 를 보세요.
