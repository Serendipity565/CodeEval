import java.util.ArrayList;
import java.util.Scanner;

public class Main {

    public static void main(String[] args) {
        Scanner input = new Scanner(System.in);
        ArrayList<Character> keyBordArray = new ArrayList<>();
        String word;
        int res = 0;
        int indexPrev = 0;

        int timesOfCalc = Integer.parseInt(input.nextLine());

        int i = 0;
        while (i < timesOfCalc) {
            for (char s : input.nextLine().toCharArray()) {
                keyBordArray.add(s);
            }
            word = input.nextLine();

            for(char s : word.toCharArray()){
                indexPrev = keyBordArray.indexOf(s);
                break;
            }

            for(char s : word.toCharArray()){
                res+=Math.abs(indexPrev - (keyBordArray.indexOf(s)));
                indexPrev = keyBordArray.indexOf(s);
            }

            i++;
            System.out.println(res);
            res = 0;
            keyBordArray.clear();
        }

    }


}
