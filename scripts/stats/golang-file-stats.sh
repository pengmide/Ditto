#!/bin/bash
#
# Go 项目文件统计脚本
# 统计 golang 目录下的文件数量、空文件数量及占比
#

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
GOLANG_DIR="${PROJECT_ROOT}/golang"

# 颜色定义
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# 检查目录是否存在
if [ ! -d "$GOLANG_DIR" ]; then
    echo -e "${RED}错误: 目录 $GOLANG_DIR 不存在${NC}"
    exit 1
fi

echo -e "${BLUE}=====================================${NC}"
echo -e "${BLUE}     Go 项目文件统计${NC}"
echo -e "${BLUE}=====================================${NC}"
echo ""

# 统计总文件数
echo -e "${YELLOW}正在统计...${NC}"
TOTAL_FILES=$(find "$GOLANG_DIR" -type f | wc -l)

# 统计空文件数
EMPTY_FILES=$(find "$GOLANG_DIR" -type f -empty | wc -l)

# 统计非空文件数
NON_EMPTY_FILES=$((TOTAL_FILES - EMPTY_FILES))

# 计算空文件占比
if [ $TOTAL_FILES -gt 0 ]; then
    EMPTY_PERCENTAGE=$(echo "scale=2; $EMPTY_FILES * 100 / $TOTAL_FILES" | bc)
    NON_EMPTY_PERCENTAGE=$(echo "scale=2; $NON_EMPTY_FILES * 100 / $TOTAL_FILES" | bc)
else
    EMPTY_PERCENTAGE="0.00"
    NON_EMPTY_PERCENTAGE="0.00"
fi

echo ""
echo -e "${GREEN}统计结果:${NC}"
echo "--------------------------------------"
printf "%-20s: %6d (%6.2f%%)\n" "总文件数" "$TOTAL_FILES" "100.00"
printf "%-20s: %6d (%6.2f%%)\n" "空文件数" "$EMPTY_FILES" "$EMPTY_PERCENTAGE"
printf "%-20s: %6d (%6.2f%%)\n" "非空文件数" "$NON_EMPTY_FILES" "$NON_EMPTY_PERCENTAGE"
echo "--------------------------------------"

# 显示空文件列表（可选）
if [ "$1" == "--details" ] || [ "$1" == "-d" ]; then
    echo ""
    echo -e "${BLUE}空文件列表 (前 5 个):${NC}"
    find "$GOLANG_DIR" -type f -empty | head -5 | sed 's#^#  #'
fi

echo ""
echo -e "${GREEN}统计完成!${NC}"
